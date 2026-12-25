package superagent

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Icatme/pi-go/agent"
)

func TestPiWorkerObserveExecutionEmitsStructuredSteps(t *testing.T) {
	step := 0
	worker, err := PiWorker(agent.AgentDefinition{
		Name: "obs-worker",
		Model: agent.StreamFunc(func(_ context.Context, _ agent.ModelRequest) (agent.AssistantStream, error) {
			step++
			if step == 1 {
				return &staticTestStream{msg: agent.Message{
					Role:       agent.RoleAssistant,
					Provider:   "openai",
					Model:      "gpt-5.4",
					StopReason: agent.StopReasonToolUse,
					ToolCalls:  []agent.ToolCall{{ID: "c1", Name: "lookup", Arguments: json.RawMessage(`{}`)}},
					Usage:      &agent.Usage{InputTokens: 500, OutputTokens: 40, CacheReadTokens: 300, TotalTokens: 540},
				}}, nil
			}
			return &staticTestStream{msg: agent.Message{
				Role:       agent.RoleAssistant,
				Provider:   "openai",
				Model:      "gpt-5.4",
				StopReason: agent.StopReasonStop,
				Parts:      []agent.Part{agent.NewTextPart("done")},
				Usage:      &agent.Usage{InputTokens: 600, OutputTokens: 30, CacheReadTokens: 450, TotalTokens: 630},
			}}, nil
		}),
		Tools: []agent.ToolDefinition{{
			Name:       "lookup",
			Parameters: map[string]any{"type": "object", "properties": map[string]any{}},
			Execute:    func(context.Context, agent.ToolExecutionContext) (agent.ToolResult, error) { return agent.ToolResult{}, nil },
		}},
	})
	if err != nil {
		t.Fatal(err)
	}

	var events []ExecutionEvent
	out, err := worker(t.Context(), Job{
		TaskID:     "task-1",
		DeliveryID: "del-1",
		Trigger:    Trigger{ID: "evt-1", Source: "chat", Thread: "th-1", Kind: "request", Text: "check"},
		ObserveExecution: func(ev ExecutionEvent) {
			events = append(events, ev)
		},
	})
	if err != nil || out.Status != "completed" {
		t.Fatalf("worker failed: out=%+v err=%v", out, err)
	}

	wantKinds := []string{"turn_start", "model_step", "tool_start", "tool_end", "turn_end", "turn_start", "model_step", "turn_end"}
	if len(events) != len(wantKinds) {
		t.Fatalf("events=%d want=%d: %+v", len(events), len(wantKinds), events)
	}
	for i, kind := range wantKinds {
		if events[i].Kind != kind || events[i].TaskID != "task-1" || events[i].DeliveryID != "del-1" || events[i].RunID == "" {
			t.Fatalf("event %d mismatch: got %+v want kind=%s", i, events[i], kind)
		}
	}
	if events[1].StepUsage == nil || !events[1].StepUsage.UsageKnown || events[1].StepUsage.CacheReadTokens != 300 {
		t.Fatalf("unexpected step 1 usage: %+v", events[1].StepUsage)
	}
	if events[2].ToolName != "lookup" || events[2].ToolCallID != "c1" || events[2].IsChildTool {
		t.Fatalf("unexpected tool_start event: %+v", events[2])
	}
	if events[6].Step != 2 || events[6].StepUsage == nil || events[6].StepUsage.TotalTokens != 630 {
		t.Fatalf("unexpected step 2 usage: %+v", events[6])
	}
}

type staticTestStream struct{ msg agent.Message }

func (s *staticTestStream) Events() <-chan agent.AssistantEvent {
	ch := make(chan agent.AssistantEvent)
	close(ch)
	return ch
}
func (s *staticTestStream) Wait() (agent.Message, error) { return s.msg, nil }
func (s *staticTestStream) Close() error                 { return nil }
