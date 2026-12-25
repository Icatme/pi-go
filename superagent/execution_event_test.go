package superagent

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"

	"github.com/Icatme/pi-go/agent"
	"github.com/Icatme/pi-go/executionreceipt"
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

func TestPiWorkerSteerBeforeToolDispatchDoesNotPoisonStatusOrMetrics(t *testing.T) {
	var sendExecuted atomic.Int32
	var steered atomic.Bool
	var observer ToolCallObserver
	step := 0
	worker, err := PiWorker(agent.AgentDefinition{
		Name:                    "steered-worker",
		SteerBeforeToolDispatch: true,
		FinishTurn:              observer.FinishTurn,
		Model: agent.StreamFunc(func(_ context.Context, _ agent.ModelRequest) (agent.AssistantStream, error) {
			step++
			switch step {
			case 1:
				return &staticTestStream{msg: agent.Message{
					Role:       agent.RoleAssistant,
					StopReason: agent.StopReasonToolUse,
					ToolCalls:  []agent.ToolCall{{ID: "c-read", Name: "lookup", Arguments: json.RawMessage(`{}`)}},
				}}, nil
			case 2:
				steered.Store(true)
				return &staticTestStream{msg: agent.Message{
					Role:       agent.RoleAssistant,
					StopReason: agent.StopReasonToolUse,
					ToolCalls:  []agent.ToolCall{{ID: "c-send", Name: "send_msg", Arguments: json.RawMessage(`{"text":"old"}`)}},
				}}, nil
			default:
				return &staticTestStream{msg: agent.Message{
					Role:       agent.RoleAssistant,
					StopReason: agent.StopReasonStop,
					Parts:      []agent.Part{agent.NewTextPart("Updated per your instruction.")},
				}}, nil
			}
		}),
		Tools: []agent.ToolDefinition{
			{
				Name:       "lookup",
				Parameters: map[string]any{"type": "object", "properties": map[string]any{}},
				Execute: func(ctx context.Context, _ agent.ToolExecutionContext) (agent.ToolResult, error) {
					executionreceipt.ReportLocalCommit(ctx)
					return agent.ToolResult{Content: []agent.Part{agent.NewTextPart(`{"ok":true}`)}}, nil
				},
			},
			{
				Name:       "send_msg",
				Parameters: map[string]any{"type": "object", "properties": map[string]any{"text": map[string]any{"type": "string"}}},
				Execute: func(context.Context, agent.ToolExecutionContext) (agent.ToolResult, error) {
					sendExecuted.Add(1)
					return agent.ToolResult{}, nil
				},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	var observed []ExecutionEvent
	out, err := worker(t.Context(), Job{
		TaskID:     "task-steer",
		DeliveryID: "del-steer",
		Trigger:    Trigger{ID: "evt-1", Source: "chat", Thread: "th-1", Kind: "request", Text: "check and send"},
		TakeSteering: func(_ context.Context, _ agent.QueueMode) ([]agent.Message, error) {
			if steered.Swap(false) {
				return []agent.Message{agent.NewUserTextMessage("hold off, just summarize")}, nil
			}
			return nil, nil
		},
		ObserveExecution: func(ev ExecutionEvent) {
			observed = append(observed, ev)
		},
	})
	if err != nil {
		t.Fatalf("worker failed: %v", err)
	}
	if out.Status != "completed" || out.NeedsReview || sendExecuted.Load() != 0 {
		t.Fatalf("unexpected outcome: status=%s needsReview=%t sendExecuted=%d summary=%q", out.Status, out.NeedsReview, sendExecuted.Load(), out.Summary)
	}
	for _, ev := range observed {
		if ev.Kind == "tool_end" && ev.ToolName == "send_msg" && ev.IsError {
			t.Fatalf("steered-skipped tool_end should not report IsError=true: %+v", ev)
		}
	}
	metrics := observer.Snapshot()
	if metrics.ToolAttempts != 1 || metrics.FirstToolSuccess == nil || !*metrics.FirstToolSuccess {
		t.Fatalf("expected only lookup counted as attempt with first success, got %+v", metrics)
	}
}
