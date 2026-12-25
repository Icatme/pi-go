package agent

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestSteerBeforeToolDispatchSkipsPendingBatch(t *testing.T) {
	var executed atomic.Int32
	var steered atomic.Bool
	step := 0
	model := StreamFunc(func(_ context.Context, req ModelRequest) (AssistantStream, error) {
		step++
		if step == 1 {
			// Simulate a user steering message arriving while the model was generating.
			steered.Store(true)
			return &usageTestAssistantStream{message: Message{
				Role:       RoleAssistant,
				StopReason: StopReasonToolUse,
				ToolCalls:  []ToolCall{{ID: "c1", Name: "send_msg", Arguments: json.RawMessage(`{"text":"old"}`)}},
			}}, nil
		}
		var sawSkipped, sawSteering bool
		for _, m := range req.Messages {
			if m.Role == RoleTool && m.ToolResult != nil && m.ToolResult.ToolCallID == "c1" && m.ToolResult.Provenance == ToolResultProvenanceSkippedBySteering {
				sawSkipped = true
			}
			if m.Role == RoleUser && len(m.Parts) > 0 && m.Parts[0].Text == "stop, change content" {
				sawSteering = true
			}
		}
		if !sawSkipped || !sawSteering {
			return nil, errors.New("expected skipped tool result and steering message before step 2")
		}
		return &usageTestAssistantStream{message: Message{
			Role:       RoleAssistant,
			StopReason: StopReasonStop,
			Parts:      []Part{NewTextPart("Updated as requested.")},
		}}, nil
	})

	runner, err := NewRunner(AgentDefinition{
		Name:                    "pre-steer",
		Model:                   model,
		SteerBeforeToolDispatch: true,
		Tools: []ToolDefinition{{
			Name:        "send_msg",
			Description: "send",
			Parameters:  map[string]any{"type": "object", "properties": map[string]any{"text": map[string]any{"type": "string"}}},
			Execute: func(context.Context, ToolExecutionContext) (ToolResult, error) {
				executed.Add(1)
				return ToolResult{}, nil
			},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	stream := runner.RunWithHooks(t.Context(), AgentSnapshot{}, []Message{NewUserTextMessage("send old")}, LoopHooks{
		GetSteeringMessages: func(context.Context) ([]Message, error) {
			if steered.Swap(false) {
				return []Message{NewUserTextMessage("stop, change content")}, nil
			}
			return nil, nil
		},
	})
	var starts, ends int
	for ev := range stream.Events() {
		if ev.Type == EventToolExecutionStart {
			starts++
		}
		if ev.Type == EventToolExecutionEnd {
			ends++
		}
	}
	snap, err := stream.Wait()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if executed.Load() != 0 || starts != 1 || ends != 1 || step != 2 {
		t.Fatalf("executed=%d starts=%d ends=%d step=%d", executed.Load(), starts, ends, step)
	}
	if len(snap.Messages) == 0 || snap.Messages[len(snap.Messages)-1].Parts[0].Text != "Updated as requested." {
		t.Fatalf("unexpected final snapshot: %+v", snap.Messages)
	}
}

func TestLoopGuardStopsRepeatedFailedToolCalls(t *testing.T) {
	var attempts atomic.Int32
	model := StreamFunc(func(_ context.Context, _ ModelRequest) (AssistantStream, error) {
		return &usageTestAssistantStream{message: Message{
			Role:       RoleAssistant,
			StopReason: StopReasonToolUse,
			ToolCalls:  []ToolCall{{ID: "call-" + string(rune('0'+attempts.Load())), Name: "bad_tool", Arguments: json.RawMessage(`{"b":2,"a":1}`)}},
		}}, nil
	})
	runner, err := NewRunner(AgentDefinition{
		Model:     model,
		MaxTurns:  10,
		LoopGuard: LoopGuard{MaxRepeatedFailedCalls: 2},
		Tools: []ToolDefinition{{
			Name:        "bad_tool",
			Description: "always fails",
			Parameters:  map[string]any{"type": "object", "properties": map[string]any{"a": map[string]any{"type": "integer"}, "b": map[string]any{"type": "integer"}}},
			Execute: func(context.Context, ToolExecutionContext) (ToolResult, error) {
				attempts.Add(1)
				return ToolResult{}, errors.New("invalid target")
			},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	stream := runner.Run(t.Context(), AgentSnapshot{}, []Message{NewUserTextMessage("go")})
	for range stream.Events() {
	}
	_, err = stream.Wait()
	if !errors.Is(err, ErrRepeatedToolCallLoop) || attempts.Load() != 2 {
		t.Fatalf("err=%v attempts=%d, want ErrRepeatedToolCallLoop after 2", err, attempts.Load())
	}
}

func TestRunLimitsEnforcesTokenAndDurationBudgets(t *testing.T) {
	t.Run("tokens", func(t *testing.T) {
		step := 0
		model := StreamFunc(func(_ context.Context, _ ModelRequest) (AssistantStream, error) {
			step++
			return &usageTestAssistantStream{message: Message{
				Role:       RoleAssistant,
				StopReason: StopReasonToolUse,
				ToolCalls:  []ToolCall{{ID: "t1", Name: "noop", Arguments: json.RawMessage(`{}`)}},
				Usage:      &Usage{InputTokens: 600, OutputTokens: 100, TotalTokens: 700},
			}}, nil
		})
		runner, err := NewRunner(AgentDefinition{
			Model:     model,
			MaxTurns:  10,
			RunLimits: RunLimits{MaxTotalTokens: 1000},
			Tools: []ToolDefinition{{
				Name:       "noop",
				Parameters: map[string]any{"type": "object", "properties": map[string]any{}},
				Execute:    func(context.Context, ToolExecutionContext) (ToolResult, error) { return ToolResult{}, nil },
			}},
		})
		if err != nil {
			t.Fatal(err)
		}
		stream := runner.Run(t.Context(), AgentSnapshot{}, []Message{NewUserTextMessage("go")})
		for range stream.Events() {
		}
		_, err = stream.Wait()
		if !errors.Is(err, ErrRunBudgetExceeded) || step != 2 {
			t.Fatalf("err=%v step=%d, want ErrRunBudgetExceeded before step 3", err, step)
		}
	})

	t.Run("duration", func(t *testing.T) {
		model := StreamFunc(func(_ context.Context, _ ModelRequest) (AssistantStream, error) {
			time.Sleep(15 * time.Millisecond)
			return &usageTestAssistantStream{message: Message{
				Role:       RoleAssistant,
				StopReason: StopReasonToolUse,
				ToolCalls:  []ToolCall{{ID: "t1", Name: "noop", Arguments: json.RawMessage(`{}`)}},
			}}, nil
		})
		runner, err := NewRunner(AgentDefinition{
			Model:     model,
			MaxTurns:  10,
			RunLimits: RunLimits{MaxDuration: 10 * time.Millisecond},
			Tools: []ToolDefinition{{
				Name:       "noop",
				Parameters: map[string]any{"type": "object", "properties": map[string]any{}},
				Execute:    func(context.Context, ToolExecutionContext) (ToolResult, error) { return ToolResult{}, nil },
			}},
		})
		if err != nil {
			t.Fatal(err)
		}
		stream := runner.Run(t.Context(), AgentSnapshot{}, []Message{NewUserTextMessage("go")})
		for range stream.Events() {
		}
		_, err = stream.Wait()
		if !errors.Is(err, ErrRunBudgetExceeded) {
			t.Fatalf("err=%v, want ErrRunBudgetExceeded", err)
		}
	})
}

func TestTurnUpdateSystemPromptPreservesToolResolver(t *testing.T) {
	var resolveCalls atomic.Int32
	step := 0
	model := StreamFunc(func(_ context.Context, req ModelRequest) (AssistantStream, error) {
		step++
		if step == 1 {
			return &usageTestAssistantStream{message: Message{
				Role:       RoleAssistant,
				StopReason: StopReasonToolUse,
				ToolCalls:  []ToolCall{{ID: "t1", Name: "dyn", Arguments: json.RawMessage(`{}`)}},
			}}, nil
		}
		if req.SystemPrompt != "updated prompt" || len(req.Tools) != 1 || req.Tools[0].Name != "dyn" {
			return nil, errors.New("ToolResolver or updated prompt lost on turn 2")
		}
		return &usageTestAssistantStream{message: Message{
			Role:       RoleAssistant,
			StopReason: StopReasonStop,
			Parts:      []Part{NewTextPart("ok")},
		}}, nil
	})
	runner, err := NewRunner(AgentDefinition{
		Model:        model,
		SystemPrompt: "initial prompt",
		ToolResolver: func(_ context.Context, _ AgentSnapshot) ([]ToolDefinition, error) {
			resolveCalls.Add(1)
			return []ToolDefinition{{
				Name:       "dyn",
				Parameters: map[string]any{"type": "object", "properties": map[string]any{}},
				Execute:    func(context.Context, ToolExecutionContext) (ToolResult, error) { return ToolResult{}, nil },
			}}, nil
		},
		PrepareNextTurn: func(_ context.Context, _ PrepareNextTurnContext) (*AgentLoopTurnUpdate, error) {
			next := "updated prompt"
			return &AgentLoopTurnUpdate{SystemPrompt: &next}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	stream := runner.Run(t.Context(), AgentSnapshot{}, []Message{NewUserTextMessage("go")})
	for range stream.Events() {
	}
	if _, err := stream.Wait(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resolveCalls.Load() != 2 {
		t.Fatalf("expected ToolResolver called on both turns, got %d", resolveCalls.Load())
	}
}

func TestSteerBeforeToolDispatchPreservesInputOnEarlyReturn(t *testing.T) {
	for _, tc := range []struct {
		name      string
		finishErr error
		action    AgentTurnAction
	}{
		{name: "turn_action_end", action: TurnActionEnd},
		{name: "finish_turn_error", finishErr: errors.New("finish failed")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var steered atomic.Bool
			model := StreamFunc(func(_ context.Context, _ ModelRequest) (AssistantStream, error) {
				steered.Store(true)
				return &usageTestAssistantStream{message: Message{
					Role:       RoleAssistant,
					StopReason: StopReasonToolUse,
					ToolCalls:  []ToolCall{{ID: "c1", Name: "send_msg", Arguments: json.RawMessage(`{"text":"old"}`)}},
				}}, nil
			})
			runner, err := NewRunner(AgentDefinition{
				Name:                    "pre-steer-early",
				Model:                   model,
				SteerBeforeToolDispatch: true,
				Tools: []ToolDefinition{{
					Name:       "send_msg",
					Parameters: map[string]any{"type": "object", "properties": map[string]any{"text": map[string]any{"type": "string"}}},
					Execute:    func(context.Context, ToolExecutionContext) (ToolResult, error) { return ToolResult{}, nil },
				}},
				FinishTurn: func(context.Context, AgentTurnContext) (AgentTurnDecision, error) {
					return AgentTurnDecision{Action: tc.action}, tc.finishErr
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			stream := runner.RunWithHooks(t.Context(), AgentSnapshot{}, []Message{NewUserTextMessage("send old")}, LoopHooks{
				GetSteeringMessages: func(context.Context) ([]Message, error) {
					if steered.Swap(false) {
						return []Message{NewUserTextMessage("do not lose this")}, nil
					}
					return nil, nil
				},
			})
			for range stream.Events() {
			}
			snap, err := stream.Wait()
			if tc.finishErr != nil {
				if !errors.Is(err, tc.finishErr) {
					t.Fatalf("err=%v want %v", err, tc.finishErr)
				}
			} else if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			var foundSteering bool
			for _, m := range snap.Messages {
				if m.Role == RoleUser && len(m.Parts) > 0 && m.Parts[0].Text == "do not lose this" {
					foundSteering = true
				}
			}
			if !foundSteering {
				t.Fatalf("dequeued pre-dispatch steering message was lost: %+v", snap.Messages)
			}
		})
	}
}

func TestLoopGuardStopsRepeatedIdenticalSuccessfulToolCalls(t *testing.T) {
	t.Run("stagnant_ignores_volatile_fields", func(t *testing.T) {
		var attempts atomic.Int32
		model := StreamFunc(func(_ context.Context, _ ModelRequest) (AssistantStream, error) {
			n := attempts.Load()
			return &usageTestAssistantStream{message: Message{
				Role:       RoleAssistant,
				StopReason: StopReasonToolUse,
				ToolCalls:  []ToolCall{{ID: "poll-" + string(rune('a'+n)), Name: "status", Arguments: json.RawMessage(`{"id":"job-1"}`)}},
			}}, nil
		})
		runner, err := NewRunner(AgentDefinition{
			Model:     model,
			MaxTurns:  10,
			LoopGuard: LoopGuard{MaxRepeatedIdenticalCalls: 3},
			Tools: []ToolDefinition{{
				Name:       "status",
				Parameters: map[string]any{"type": "object", "properties": map[string]any{"id": map[string]any{"type": "string"}}},
				Execute: func(context.Context, ToolExecutionContext) (ToolResult, error) {
					n := attempts.Add(1)
					payload, _ := json.Marshal(map[string]any{
						"status":         "running",
						"durationMs":     n * 10,
						"captured_as_of": time.Now().Add(time.Duration(n) * time.Second).Format(time.RFC3339),
						"request_id":     "req-" + string(rune('0'+n)),
					})
					return ToolResult{Content: []Part{NewTextPart(string(payload))}}, nil
				},
			}},
		})
		if err != nil {
			t.Fatal(err)
		}
		stream := runner.Run(t.Context(), AgentSnapshot{}, []Message{NewUserTextMessage("check status")})
		for range stream.Events() {
		}
		_, err = stream.Wait()
		if !errors.Is(err, ErrRepeatedToolCallLoop) || attempts.Load() != 3 {
			t.Fatalf("err=%v attempts=%d, want ErrRepeatedToolCallLoop after 3", err, attempts.Load())
		}
	})

	t.Run("changing_output_is_allowed", func(t *testing.T) {
		var attempts atomic.Int32
		model := StreamFunc(func(_ context.Context, _ ModelRequest) (AssistantStream, error) {
			n := attempts.Load()
			if n >= 4 {
				return &usageTestAssistantStream{message: Message{
					Role:       RoleAssistant,
					StopReason: StopReasonStop,
					Parts:      []Part{NewTextPart("done")},
				}}, nil
			}
			return &usageTestAssistantStream{message: Message{
				Role:       RoleAssistant,
				StopReason: StopReasonToolUse,
				ToolCalls:  []ToolCall{{ID: "poll-" + string(rune('a'+n)), Name: "status", Arguments: json.RawMessage(`{"id":"job-1"}`)}},
			}}, nil
		})
		runner, err := NewRunner(AgentDefinition{
			Model:     model,
			MaxTurns:  10,
			LoopGuard: LoopGuard{MaxRepeatedIdenticalCalls: 3},
			Tools: []ToolDefinition{{
				Name:       "status",
				Parameters: map[string]any{"type": "object", "properties": map[string]any{"id": map[string]any{"type": "string"}}},
				Execute: func(context.Context, ToolExecutionContext) (ToolResult, error) {
					n := attempts.Add(1)
					payload, _ := json.Marshal(map[string]any{"progress": n * 25})
					return ToolResult{Content: []Part{NewTextPart(string(payload))}}, nil
				},
			}},
		})
		if err != nil {
			t.Fatal(err)
		}
		stream := runner.Run(t.Context(), AgentSnapshot{}, []Message{NewUserTextMessage("poll")})
		for range stream.Events() {
		}
		if _, err := stream.Wait(); err != nil {
			t.Fatalf("unexpected error for changing poll output: %v", err)
		}
		if attempts.Load() != 4 {
			t.Fatalf("attempts=%d want 4", attempts.Load())
		}
	})

	t.Run("steering_resets_consecutive_count", func(t *testing.T) {
		var attempts atomic.Int32
		var steered atomic.Bool
		model := StreamFunc(func(_ context.Context, _ ModelRequest) (AssistantStream, error) {
			n := attempts.Load()
			if n >= 3 {
				return &usageTestAssistantStream{message: Message{
					Role:       RoleAssistant,
					StopReason: StopReasonStop,
					Parts:      []Part{NewTextPart("done after steer")},
				}}, nil
			}
			return &usageTestAssistantStream{message: Message{
				Role:       RoleAssistant,
				StopReason: StopReasonToolUse,
				ToolCalls:  []ToolCall{{ID: "poll-" + string(rune('a'+n)), Name: "status", Arguments: json.RawMessage(`{"id":"job-1"}`)}},
			}}, nil
		})
		runner, err := NewRunner(AgentDefinition{
			Model:     model,
			MaxTurns:  10,
			LoopGuard: LoopGuard{MaxRepeatedIdenticalCalls: 3},
			Tools: []ToolDefinition{{
				Name:       "status",
				Parameters: map[string]any{"type": "object", "properties": map[string]any{"id": map[string]any{"type": "string"}}},
				Execute: func(context.Context, ToolExecutionContext) (ToolResult, error) {
					if attempts.Add(1) == 2 {
						steered.Store(true)
					}
					return ToolResult{Content: []Part{NewTextPart(`{"status":"same"}`)}}, nil
				},
			}},
		})
		if err != nil {
			t.Fatal(err)
		}
		stream := runner.RunWithHooks(t.Context(), AgentSnapshot{}, []Message{NewUserTextMessage("poll")}, LoopHooks{
			GetSteeringMessages: func(context.Context) ([]Message, error) {
				if steered.Swap(false) {
					return []Message{NewUserTextMessage("check one more time")}, nil
				}
				return nil, nil
			},
		})
		for range stream.Events() {
		}
		if _, err := stream.Wait(); err != nil {
			t.Fatalf("unexpected error after steering reset: %v", err)
		}
		if attempts.Load() != 3 {
			t.Fatalf("attempts=%d want 3", attempts.Load())
		}
	})

	t.Run("negative_limit_rejected", func(t *testing.T) {
		_, err := NewRunner(AgentDefinition{
			Model:     StreamFunc(func(context.Context, ModelRequest) (AssistantStream, error) { return nil, nil }),
			LoopGuard: LoopGuard{MaxRepeatedIdenticalCalls: -1},
		})
		if !errors.Is(err, ErrRepeatedToolCallLoop) {
			t.Fatalf("err=%v want ErrRepeatedToolCallLoop", err)
		}
	})
}
