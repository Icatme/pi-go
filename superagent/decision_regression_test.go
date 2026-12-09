package superagent

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Icatme/pi-go/agent"
)

func TestDecisionRouterOpenAIStrictFeedback(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Text struct {
				Format struct {
					Strict bool
					Schema struct {
						Required             []string
						Properties           map[string]json.RawMessage
						AdditionalProperties *bool
					}
				}
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		format := req.Text.Format
		if !format.Strict || format.Schema.AdditionalProperties == nil || *format.Schema.AdditionalProperties ||
			len(format.Schema.Properties) != 2 || !slices.Equal(format.Schema.Required, []string{"action", "task_id"}) {
			t.Errorf("invalid strict routing schema: %+v", format)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: "+`{"type":"response.completed","response":{"id":"resp_route","status":"completed","output":[{"type":"message","id":"msg","role":"assistant","content":[{"type":"output_text","text":"{\"action\":\"ignore\",\"task_id\":\"\"}"}]}]}}`+"\n\n")
	}))
	defer server.Close()
	model, err := PigoDecisionModel(agent.AgentDefinition{DefaultModel: agent.ModelRef{
		Provider: "openai", Model: "gpt-5.4", ProviderConfig: agent.ProviderConfig{BaseURL: server.URL, APIKey: "fixture"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	router, err := NewRouter(model)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := router(t.Context(), Trigger{Text: "noise"}, nil); err != nil || got != (Route{Action: "ignore"}) {
		t.Fatal(got, err)
	}
}

func TestDecisionRouterCalibratedAndOfflineFeedback(t *testing.T) {
	task := TaskInfo{ID: "listed"}
	for _, action := range []string{"new", "ignore", "attach"} {
		t.Run(action, func(t *testing.T) {
			router, err := NewRouter(func(_ context.Context, prompt DecisionPrompt) (json.RawMessage, error) {
				return prompt.Assemble(map[string]DecisionAnswer{"action": {Kind: DecisionQuestionKindChoice, Choice: action}})
			})
			if err != nil {
				t.Fatal(err)
			}
			want := Route{Action: action}
			if action == "attach" {
				want.TaskID = task.ID
			}
			if got, err := router(t.Context(), Trigger{}, []TaskInfo{task}); err != nil || got != want {
				t.Fatal(got, err)
			}
		})
	}
	model, err := PigoDecisionModel(agent.AgentDefinition{Model: OfflineModel()})
	if err != nil {
		t.Fatal(err)
	}
	router, err := NewRouter(model)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := router(t.Context(), Trigger{Kind: "request", Text: "start"}, nil); err != nil || got != (Route{Action: "new"}) {
		t.Fatal(got, err)
	}
}

func TestDecisionStreamCancellationAndEventFailure(t *testing.T) {
	for _, phase := range []string{"events", "wait", "error"} {
		t.Run(phase, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			started, closed := make(chan struct{}), make(chan struct{})
			eventErr := errors.New("backend failed")
			model, err := PigoDecisionModel(agent.AgentDefinition{Model: agent.StreamFunc(func(context.Context, agent.ModelRequest) (agent.AssistantStream, error) {
				events := make(chan agent.AssistantEvent, 1)
				switch phase {
				case "events":
					close(started)
				case "wait":
					close(events)
				case "error":
					events <- agent.AssistantEvent{Type: agent.AssistantEventError, Err: eventErr}
				}
				return assessmentStream{events: events, close: func() error { close(closed); return nil }, wait: func() (agent.Message, error) {
					if phase == "wait" {
						close(started)
					}
					<-closed
					return agent.NewTextMessage(agent.RoleAssistant, `{"action":"new","task_id":""}`), nil
				}}, nil
			})})
			if err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() {
				raw, err := model(ctx, DecisionPrompt{})
				if len(raw) != 0 {
					err = errors.New("failed stream returned a decision")
				}
				done <- err
			}()
			want := eventErr
			if phase != "error" {
				select {
				case <-started:
				case <-time.After(time.Second):
					t.Fatal("stream did not reach", phase)
				}
				cancel()
				want = context.Canceled
			}
			select {
			case err := <-done:
				if !errors.Is(err, want) {
					t.Fatalf("got %v, want %v", err, want)
				}
			case <-time.After(time.Second):
				t.Fatal("stream did not settle after", phase)
			}
		})
	}
}

func TestDecisionAssessorCompletePromptBudget(t *testing.T) {
	input := assessmentInput()
	for i := range input.Candidates {
		input.Candidates[i].CanAttach = true
		input.Candidates[i].Question = strings.Repeat("x", 220)
	}
	var size, calls int
	model := func(_ context.Context, prompt DecisionPrompt) (json.RawMessage, error) {
		calls++
		b, err := json.Marshal(prompt)
		size = len(b)
		return json.RawMessage(`{"action":"new","task_id":"","workload":"task"}`), err
	}
	run := func(limit int) error {
		assess, err := NewTaskAssessor(model, limit)
		if err != nil {
			t.Fatal(err)
		}
		_, err = assess(t.Context(), input)
		return err
	}
	if err := run(64 << 10); err != nil {
		t.Fatal(err)
	}
	if err := run(size); err != nil {
		t.Fatalf("exact budget %d rejected: %v", size, err)
	}
	if err := run(size - 1); !errors.Is(err, ErrInvalidTaskAssessment) || calls != 2 {
		t.Fatalf("over-budget call count %d, error %v", calls, err)
	}
}

func TestDecisionAssessorRejectsIncompleteWorkload(t *testing.T) {
	for _, workload := range []DecisionAnswer{{}, {Kind: DecisionQuestionKindNoul}, {Kind: DecisionQuestionKindChoice, Choice: "unknown"}} {
		assess, err := NewTaskAssessor(func(_ context.Context, prompt DecisionPrompt) (json.RawMessage, error) {
			answers := map[string]DecisionAnswer{"action": {Kind: DecisionQuestionKindChoice, Choice: "new"}}
			if workload.Kind != "" {
				answers["workload"] = workload
			}
			return prompt.Assemble(answers)
		}, 64<<10)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := assess(t.Context(), assessmentInput()); !errors.Is(err, ErrInvalidTaskAssessment) || got != (TaskAssessment{}) {
			t.Fatal(workload, got, err)
		}
	}
}

func TestDecisionModelDeepSeekThinkingOff(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Thinking struct{ Type string }
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Thinking.Type != "disabled" {
			t.Errorf("thinking = %q, err = %v", req.Thinking.Type, err)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: "+`{"id":"chatcmpl-test","choices":[{"index":0,"delta":{"content":"{}"},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()
	model, err := PigoDecisionModel(agent.AgentDefinition{ThinkingLevel: agent.ThinkingOff, DefaultModel: agent.ModelRef{
		Provider: "deepseek", Model: "deepseek-flash", ProviderConfig: agent.ProviderConfig{BaseURL: server.URL, APIKey: "fixture"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := model(t.Context(), DecisionPrompt{Input: json.RawMessage(`"hello"`)}); err != nil || string(got) != "{}" {
		t.Fatal(string(got), err)
	}
}
