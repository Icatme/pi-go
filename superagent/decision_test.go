package superagent_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Icatme/pi-go/agent"
	pigo "github.com/Icatme/pi-go/pkg/pigo"
	"github.com/Icatme/pi-go/superagent"
)

func TestNewTaskAssessorWithExternalAndRemoteVirtualDecisionModels(t *testing.T) {
	input := superagent.TaskAssessmentInput{
		SessionID:    "decision-session-1",
		Input:        "把刚才那个零售报告再按华东拆分一下",
		CanListTasks: true,
		Candidates: []superagent.TaskCandidate{
			{ID: "retail-task", Question: "输出本季度零售分析", RootQuestion: "零售销售分析", Status: "finished", CanAttach: true, CanReadResult: true},
			{ID: "ops-task", Question: "排查告警日志", Status: "running", CanAttach: true, CanSteer: true, CanStop: true},
		},
	}

	t.Run("external prompt-driven JSON model (no streaming, no tool call)", func(t *testing.T) {
		var sawPrompt superagent.DecisionPrompt
		assess, err := superagent.NewTaskAssessor(func(ctx context.Context, prompt superagent.DecisionPrompt) (json.RawMessage, error) {
			sawPrompt = prompt
			// External model only needs prompt.Instructions + prompt.Input -> feedback JSON (even fenced).
			return json.RawMessage("```json\n{\"action\":\"attach\",\"task_id\":\"retail-task\",\"workload\":\"task\"}\n```"), nil
		}, 64<<10)
		if err != nil {
			t.Fatalf("NewTaskAssessor: %v", err)
		}

		got, err := assess(context.Background(), input)
		if err != nil {
			t.Fatalf("assess: %v", err)
		}
		want := superagent.TaskAssessment{Action: "attach", TaskID: "retail-task", Workload: superagent.WorkloadTask}
		if got != want {
			t.Fatalf("got = %+v, want %+v", got, want)
		}
		if sawPrompt.SessionID != "decision-session-1" || sawPrompt.SchemaName != "decide_task" {
			t.Fatalf("unexpected prompt metadata: %+v", sawPrompt)
		}
		if !strings.Contains(sawPrompt.Instructions, `"action"`) || !strings.Contains(sawPrompt.Instructions, `"task_id"`) || !strings.Contains(sawPrompt.Instructions, `"workload"`) {
			t.Fatalf("instructions should define feedback JSON fields: %s", sawPrompt.Instructions)
		}
		if len(sawPrompt.Schema) == 0 || len(sawPrompt.Questions) == 0 {
			t.Fatalf("expected mirrored schema and structured questions on DecisionPrompt")
		}
	})

	t.Run("external remote virtual model using Questions + Assemble", func(t *testing.T) {
		assess, err := superagent.NewTaskAssessor(func(ctx context.Context, prompt superagent.DecisionPrompt) (json.RawMessage, error) {
			// Remote virtual gateway backed by calibrated decision probabilities.
			if _, ok := prompt.Questions["target_attach"]; !ok {
				t.Fatalf("expected target_attach question for 2 attachable candidates: %+v", prompt.Questions)
			}
			return prompt.Assemble(map[string]superagent.DecisionAnswer{
				"action":        {Kind: superagent.DecisionQuestionKindChoice, Choice: "attach", Confidence: 0.94},
				"workload":      {Kind: superagent.DecisionQuestionKindChoice, Choice: "conversation", Confidence: 0.81},
				"target_attach": {Kind: superagent.DecisionQuestionKindChoice, Choice: "c0", Confidence: 0.96},
			})
		}, 64<<10)
		if err != nil {
			t.Fatalf("NewTaskAssessor: %v", err)
		}
		got, err := assess(context.Background(), input)
		if err != nil {
			t.Fatalf("assess: %v", err)
		}
		want := superagent.TaskAssessment{Action: "attach", TaskID: "retail-task", Workload: superagent.WorkloadConversation}
		if got != want {
			t.Fatalf("got = %+v, want %+v", got, want)
		}
	})

	t.Run("ambiguous Assemble downgrades safely to clarify", func(t *testing.T) {
		assess, err := superagent.NewTaskAssessor(func(ctx context.Context, prompt superagent.DecisionPrompt) (json.RawMessage, error) {
			return prompt.Assemble(map[string]superagent.DecisionAnswer{
				"action":        {Kind: superagent.DecisionQuestionKindChoice, Choice: "attach", Confidence: 0.72},
				"workload":      {Kind: superagent.DecisionQuestionKindChoice, Choice: "conversation", Confidence: 0.80},
				"target_attach": {Kind: superagent.DecisionQuestionKindChoice, Choice: "ambiguous", Confidence: 0.65},
			})
		}, 64<<10)
		if err != nil {
			t.Fatalf("NewTaskAssessor: %v", err)
		}
		got, err := assess(context.Background(), input)
		if err != nil {
			t.Fatalf("assess: %v", err)
		}
		want := superagent.TaskAssessment{Action: "clarify", TaskID: "", Workload: superagent.WorkloadConversation}
		if got != want {
			t.Fatalf("got = %+v, want %+v", got, want)
		}
	})

	t.Run("host eligibility and budget strictly enforced", func(t *testing.T) {
		assess, err := superagent.NewTaskAssessor(func(ctx context.Context, prompt superagent.DecisionPrompt) (json.RawMessage, error) {
			// Attempt to choose stop on retail-task which has CanStop=false.
			return json.RawMessage(`{"action":"stop","task_id":"retail-task","workload":"light"}`), nil
		}, 64<<10)
		if err != nil {
			t.Fatalf("NewTaskAssessor: %v", err)
		}
		if _, err := assess(context.Background(), input); !errors.Is(err, superagent.ErrInvalidTaskAssessment) {
			t.Fatalf("expected ErrInvalidTaskAssessment for unauthorized stop target, got %v", err)
		}

		var hits atomic.Int32
		tiny, err := superagent.NewTaskAssessor(func(ctx context.Context, prompt superagent.DecisionPrompt) (json.RawMessage, error) {
			hits.Add(1)
			return json.RawMessage(`{"action":"new","task_id":"","workload":"light"}`), nil
		}, 1024)
		if err != nil {
			t.Fatalf("NewTaskAssessor tiny: %v", err)
		}
		if _, err := tiny(context.Background(), input); !errors.Is(err, superagent.ErrInvalidTaskAssessment) || hits.Load() != 0 {
			t.Fatalf("expected budget rejection before model call, hits=%d err=%v", hits.Load(), err)
		}
	})
}

func TestPigoDecisionModelDirectDecisionAndGenerativeAndRemoteVirtual(t *testing.T) {
	input := superagent.TaskAssessmentInput{
		SessionID: "pigo-decision-1",
		Input:     "停掉排查告警那个任务",
		Candidates: []superagent.TaskCandidate{
			{ID: "retail-task", Question: "输出零售分析", Status: "finished", CanAttach: true},
			{ID: "ops-task", Question: "排查告警日志", Status: "running", CanStop: true},
		},
	}

	t.Run("PigoDecisionModel with google/gemini-decision-1 calls POST /decisions directly", func(t *testing.T) {
		var gotPath string
		var gotModel string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotPath = r.URL.Path
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			gotModel, _ = body["model"].(string)
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{
				"answers": {
					"action": {"type": "choice", "choice": "stop", "probabilities": {"stop": 0.97, "clarify": 0.03}, "confidence": 0.97},
					"workload": {"type": "choice", "choice": "task", "probabilities": {"task": 0.6, "light": 0.4}, "confidence": 0.6}
				},
				"usage": {"total_input_tokens": 180, "total_output_tokens": 0, "total_tokens": 180}
			}`)
		}))
		defer server.Close()

		model, err := superagent.PigoDecisionModel(agent.AgentDefinition{
			DefaultModel: agent.ModelRef{
				Provider:       "google",
				Model:          "gemini-decision-1",
				ProviderConfig: agent.ProviderConfig{BaseURL: server.URL, APIKey: "fixture-key"},
			},
		})
		if err != nil {
			t.Fatalf("PigoDecisionModel: %v", err)
		}
		assess, err := superagent.NewTaskAssessor(model, 64<<10)
		if err != nil {
			t.Fatalf("NewTaskAssessor: %v", err)
		}
		got, err := assess(context.Background(), input)
		if err != nil {
			t.Fatalf("assess: %v", err)
		}
		want := superagent.TaskAssessment{Action: "stop", TaskID: "ops-task", Workload: superagent.WorkloadLight}
		if got != want || gotPath != "/decisions" || gotModel != "gemini-decision-1" {
			t.Fatalf("got=%+v path=%q model=%q", got, gotPath, gotModel)
		}
	})

	t.Run("PigoModelDecisionModel supports unregistered remote virtual model ID", func(t *testing.T) {
		var gotModel string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			gotModel, _ = body["model"].(string)
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{
				"answers": {
					"action": {"type": "choice", "choice": "new", "probabilities": {"new": 0.95, "clarify": 0.05}, "confidence": 0.95},
					"workload": {"type": "choice", "choice": "light", "probabilities": {"light": 0.9, "conversation": 0.1}, "confidence": 0.9}
				}
			}`)
		}))
		defer server.Close()

		remoteVirtual := pigo.Model{
			ID:       "virtual/fast-decision-router",
			Provider: "google",
			API:      "google-decisions",
			BaseURL:  server.URL,
		}
		model, err := superagent.PigoModelDecisionModel(remoteVirtual, pigo.SimpleStreamOptions{APIKey: "gateway-key"})
		if err != nil {
			t.Fatalf("PigoModelDecisionModel: %v", err)
		}
		assess, err := superagent.NewTaskAssessor(model, 64<<10)
		if err != nil {
			t.Fatalf("NewTaskAssessor: %v", err)
		}
		got, err := assess(context.Background(), input)
		if err != nil {
			t.Fatalf("assess: %v", err)
		}
		if got != (superagent.TaskAssessment{Action: "new", TaskID: "", Workload: superagent.WorkloadLight}) || gotModel != "virtual/fast-decision-router" {
			t.Fatalf("got=%+v wireModel=%q", got, gotModel)
		}
	})

	t.Run("PigoDecisionModel with generative google/gemini-4-hydrogen uses json_schema", func(t *testing.T) {
		var gotBody map[string]any
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{
				"id": "inter_decision_1",
				"status": "completed",
				"steps": [
					{"type": "model_output", "content": [{"type": "text", "text": "{\"action\":\"stop\",\"task_id\":\"ops-task\",\"workload\":\"light\"}"}]}
				]
			}`)
		}))
		defer server.Close()

		model, err := superagent.PigoDecisionModel(agent.AgentDefinition{
			DefaultModel: agent.ModelRef{
				Provider:       "google",
				Model:          "gemini-4-hydrogen",
				ProviderConfig: agent.ProviderConfig{BaseURL: server.URL, APIKey: "fixture-key"},
			},
		})
		if err != nil {
			t.Fatalf("PigoDecisionModel: %v", err)
		}
		assess, err := superagent.NewTaskAssessor(model, 64<<10)
		if err != nil {
			t.Fatalf("NewTaskAssessor: %v", err)
		}
		got, err := assess(context.Background(), input)
		if err != nil {
			t.Fatalf("assess: %v", err)
		}
		want := superagent.TaskAssessment{Action: "stop", TaskID: "ops-task", Workload: superagent.WorkloadLight}
		if got != want {
			t.Fatalf("got=%+v, want %+v", got, want)
		}
		rf, ok := gotBody["response_format"].(map[string]any)
		if !ok || rf["mime_type"] != "application/json" || rf["schema"] == nil {
			t.Fatalf("expected json_schema response_format on gemini-4-hydrogen, got %+v", gotBody["response_format"])
		}
	})
}

func TestNewRouterWithExternalAndPigoDecisionModels(t *testing.T) {
	trigger := superagent.Trigger{
		ID:     "evt-9",
		Source: "slack",
		Thread: "t-1",
		Kind:   "request",
		Text:   "Release CI passed, go ahead and publish.",
	}
	tasks := []superagent.TaskInfo{
		{ID: "billing-fix", Summary: "Fix invoice rounding"},
		{ID: "release-prep", Summary: "Publish v0.24.0 release"},
	}

	t.Run("external DecisionModel", func(t *testing.T) {
		router, err := superagent.NewRouter(func(ctx context.Context, prompt superagent.DecisionPrompt) (json.RawMessage, error) {
			return json.RawMessage(`{"action":"attach","task_id":"release-prep"}`), nil
		})
		if err != nil {
			t.Fatalf("NewRouter: %v", err)
		}
		got, err := router(context.Background(), trigger, tasks)
		if err != nil || got != (superagent.Route{Action: "attach", TaskID: "release-prep"}) {
			t.Fatalf("got=%+v err=%v", got, err)
		}
	})

	t.Run("PigoDecisionModel with gemini-decision-1", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{
				"answers": {
					"action": {"type": "choice", "choice": "attach", "probabilities": {"attach": 0.92, "new": 0.06, "ignore": 0.02}, "confidence": 0.92},
					"target": {"type": "choice", "choice": "t1", "probabilities": {"t1": 0.95, "t0": 0.03, "none": 0.02}, "confidence": 0.95}
				}
			}`)
		}))
		defer server.Close()

		model, err := superagent.PigoDecisionModel(agent.AgentDefinition{
			DefaultModel: agent.ModelRef{
				Provider:       "google",
				Model:          "gemini-decision-1",
				ProviderConfig: agent.ProviderConfig{BaseURL: server.URL, APIKey: "fixture"},
			},
		})
		if err != nil {
			t.Fatalf("PigoDecisionModel: %v", err)
		}
		router, err := superagent.NewRouter(model)
		if err != nil {
			t.Fatalf("NewRouter: %v", err)
		}
		got, err := router(context.Background(), trigger, tasks)
		if err != nil || got != (superagent.Route{Action: "attach", TaskID: "release-prep"}) {
			t.Fatalf("got=%+v err=%v", got, err)
		}
	})

	t.Run("rejects unlisted task ID from external model", func(t *testing.T) {
		router, err := superagent.NewRouter(func(ctx context.Context, prompt superagent.DecisionPrompt) (json.RawMessage, error) {
			return json.RawMessage(`{"action":"attach","task_id":"hallucinated"}`), nil
		})
		if err != nil {
			t.Fatalf("NewRouter: %v", err)
		}
		if _, err := router(context.Background(), trigger, tasks); err == nil {
			t.Fatal("expected error for hallucinated task ID")
		}
	})
}
