package superagent_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Icatme/pi-go/agent"
	pigo "github.com/Icatme/pi-go/pkg/pigo"
	"github.com/Icatme/pi-go/superagent"
)

func TestPiTaskAssessorWithGeminiDecision1DirectAndVirtualModel(t *testing.T) {
	var capturedPath string
	var capturedBody map[string]any
	var responseBody string

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedPath = r.URL.Path
		capturedBody = nil
		if err := json.NewDecoder(r.Body).Decode(&capturedBody); err != nil {
			t.Errorf("decode request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, responseBody)
	}))
	defer server.Close()

	input := superagent.TaskAssessmentInput{
		SessionID:    "session-decision-1",
		Input:        "把第一个零售分析再按华东区细化一下",
		CanListTasks: true,
		Candidates: []superagent.TaskCandidate{
			{ID: "retail-task", Question: "输出本季度零售分析", RootQuestion: "零售销售分析", Status: "finished", CanAttach: true, CanReadResult: true},
			{ID: "ops-task", Question: "排查告警日志", Status: "running", CanAttach: true, CanSteer: true, CanStop: true},
		},
	}

	t.Run("direct google/gemini-decision-1 multi-candidate attach", func(t *testing.T) {
		responseBody = `{
			"answers": {
				"action": {"type": "choice", "choice": "attach", "probabilities": {"attach": 0.94, "new": 0.04, "clarify": 0.02}, "confidence": 0.94},
				"workload": {"type": "choice", "choice": "task", "probabilities": {"task": 0.85, "conversation": 0.12, "light": 0.03}, "confidence": 0.85},
				"target_attach": {"type": "choice", "choice": "c0", "probabilities": {"c0": 0.96, "c1": 0.02, "ambiguous": 0.02}, "confidence": 0.96},
				"target_status": {"type": "choice", "choice": "c0", "probabilities": {"c0": 0.80, "c1": 0.15, "ambiguous": 0.05}, "confidence": 0.80}
			},
			"usage": {"total_input_tokens": 300, "total_output_tokens": 0, "total_tokens": 300}
		}`

		assess, err := superagent.PiTaskAssessor(agent.AgentDefinition{
			DefaultModel: agent.ModelRef{
				Provider: "google",
				Model:    "gemini-decision-1",
				ProviderConfig: agent.ProviderConfig{
					BaseURL: server.URL,
					APIKey:  "fixture-decision-key",
				},
			},
		}, 64<<10)
		if err != nil {
			t.Fatalf("PiTaskAssessor: %v", err)
		}

		got, err := assess(context.Background(), input)
		if err != nil {
			t.Fatalf("assess: %v", err)
		}
		want := superagent.TaskAssessment{Action: "attach", TaskID: "retail-task", Workload: superagent.WorkloadTask}
		if got != want {
			t.Fatalf("got = %+v, want %+v", got, want)
		}
		if capturedPath != "/decisions" || capturedBody["model"] != "gemini-decision-1" {
			t.Fatalf("unexpected wire request: path=%q body=%+v", capturedPath, capturedBody)
		}
	})

	t.Run("ambiguous target downgrades safely to clarify", func(t *testing.T) {
		responseBody = `{
			"answers": {
				"action": {"type": "choice", "choice": "attach", "probabilities": {"attach": 0.70, "clarify": 0.30}, "confidence": 0.70},
				"workload": {"type": "choice", "choice": "conversation", "probabilities": {"conversation": 0.80, "light": 0.20}, "confidence": 0.80},
				"target_attach": {"type": "choice", "choice": "ambiguous", "probabilities": {"ambiguous": 0.60, "c0": 0.20, "c1": 0.20}, "confidence": 0.60}
			}
		}`
		assess, err := superagent.PiTaskAssessor(agent.AgentDefinition{
			DefaultModel: agent.ModelRef{
				Provider:       "google",
				Model:          "gemini-decision-1",
				ProviderConfig: agent.ProviderConfig{BaseURL: server.URL, APIKey: "fixture"},
			},
		}, 64<<10)
		if err != nil {
			t.Fatalf("PiTaskAssessor: %v", err)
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

	t.Run("result/list/stop normalize workload to light and honor single eligible target", func(t *testing.T) {
		responseBody = `{
			"answers": {
				"action": {"type": "choice", "choice": "stop", "probabilities": {"stop": 0.95, "clarify": 0.05}, "confidence": 0.95},
				"workload": {"type": "choice", "choice": "task", "probabilities": {"task": 0.70, "light": 0.30}, "confidence": 0.70}
			}
		}`
		assess, err := superagent.PiTaskAssessor(agent.AgentDefinition{
			DefaultModel: agent.ModelRef{
				Provider:       "google",
				Model:          "gemini-decision-1",
				ProviderConfig: agent.ProviderConfig{BaseURL: server.URL, APIKey: "fixture"},
			},
		}, 64<<10)
		if err != nil {
			t.Fatalf("PiTaskAssessor: %v", err)
		}
		got, err := assess(context.Background(), input)
		if err != nil {
			t.Fatalf("assess: %v", err)
		}
		// Only ops-task has CanStop=true, and stop forces WorkloadLight.
		want := superagent.TaskAssessment{Action: "stop", TaskID: "ops-task", Workload: superagent.WorkloadLight}
		if got != want {
			t.Fatalf("got = %+v, want %+v", got, want)
		}
	})

	t.Run("virtual StreamModel matching capability snapshot and delegating to gemini-decision-1", func(t *testing.T) {
		responseBody = `{
			"answers": {
				"action": {"type": "choice", "choice": "steer", "probabilities": {"steer": 0.93, "clarify": 0.07}, "confidence": 0.93},
				"workload": {"type": "choice", "choice": "conversation", "probabilities": {"conversation": 0.80, "light": 0.20}, "confidence": 0.80}
			}
		}`

		// Simulate a host virtual model router that checks pigo capabilities before routing.
		virtualModel := agent.StreamFunc(func(ctx context.Context, req agent.ModelRequest) (agent.AssistantStream, error) {
			if req.Model.Provider != "virtual" || req.Model.Model != "task-assessor" {
				t.Fatalf("unexpected virtual ModelRef: %+v", req.Model)
			}
			snapshot, ok := pigo.LookupModelCapabilities("google", "gemini-decision-1")
			if !ok || snapshot.Capabilities.Streaming != pigo.CapabilitySupported || snapshot.Capabilities.Tools != pigo.CapabilitySupported {
				t.Fatalf("virtual model failed to match google/gemini-decision-1 capabilities: %+v (ok=%v)", snapshot, ok)
			}
			concreteRef := agent.ModelRef{
				Provider: "google",
				Model:    "gemini-decision-1",
				ProviderConfig: agent.ProviderConfig{
					BaseURL: server.URL,
					APIKey:  "virtual-resolved-key",
				},
			}
			backend, _, err := (agent.AgentDefinition{DefaultModel: concreteRef}).ResolveModel(ctx, agent.AgentSnapshot{})
			if err != nil {
				return nil, err
			}
			req.Model = concreteRef
			return backend.Stream(ctx, req)
		})

		assess, err := superagent.PiTaskAssessor(agent.AgentDefinition{
			DefaultModel: agent.ModelRef{Provider: "virtual", Model: "task-assessor"},
			Model:        virtualModel,
		}, 64<<10)
		if err != nil {
			t.Fatalf("PiTaskAssessor: %v", err)
		}
		got, err := assess(context.Background(), input)
		if err != nil {
			t.Fatalf("assess via virtual model: %v", err)
		}
		want := superagent.TaskAssessment{Action: "steer", TaskID: "ops-task", Workload: superagent.WorkloadConversation}
		if got != want {
			t.Fatalf("got = %+v, want %+v", got, want)
		}
	})

	t.Run("prompt blocked surfaces explicit error", func(t *testing.T) {
		responseBody = `{"prompt_feedback":{"block_reason":"safety","block_reason_message":"blocked"}}`
		assess, err := superagent.PiTaskAssessor(agent.AgentDefinition{
			DefaultModel: agent.ModelRef{
				Provider:       "google",
				Model:          "gemini-decision-1",
				ProviderConfig: agent.ProviderConfig{BaseURL: server.URL, APIKey: "fixture"},
			},
		}, 64<<10)
		if err != nil {
			t.Fatalf("PiTaskAssessor: %v", err)
		}
		if _, err := assess(context.Background(), input); err == nil || !strings.Contains(err.Error(), "blocked") {
			t.Fatalf("expected prompt blocked error, got %v", err)
		}
	})
}

func TestPiRouterWithGeminiDecision1(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/decisions" {
			t.Errorf("path = %q, want /decisions", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{
			"answers": {
				"action": {"type": "choice", "choice": "attach", "probabilities": {"attach": 0.91, "new": 0.07, "ignore": 0.02}, "confidence": 0.91},
				"target": {"type": "choice", "choice": "t1", "probabilities": {"t1": 0.94, "t0": 0.04, "none": 0.02}, "confidence": 0.94}
			},
			"usage": {"total_input_tokens": 180, "total_output_tokens": 0, "total_tokens": 180}
		}`)
	}))
	defer server.Close()

	router, err := superagent.PiRouter(agent.AgentDefinition{
		DefaultModel: agent.ModelRef{
			Provider: "google",
			Model:    "gemini-decision-1",
			ProviderConfig: agent.ProviderConfig{
				BaseURL: server.URL,
				APIKey:  "fixture-router-key",
			},
		},
	})
	if err != nil {
		t.Fatalf("PiRouter: %v", err)
	}

	route, err := router(context.Background(), superagent.Trigger{
		ID:     "evt-1",
		Source: "slack",
		Thread: "release-thread",
		Kind:   "request",
		Text:   "CI is green now, please tag v0.24.0",
	}, []superagent.TaskInfo{
		{ID: "task-billing", Summary: "Investigate invoice rounding"},
		{ID: "task-release", Summary: "Prepare release v0.24.0 checklist"},
	})
	if err != nil {
		t.Fatalf("router: %v", err)
	}
	if route.Action != "attach" || route.TaskID != "task-release" {
		t.Fatalf("route = %+v, want attach/task-release", route)
	}
}
