package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Icatme/pi-go/pkg/pigo"
)

func TestConvertPigoAssistantSnapshotPropagatesUsage(t *testing.T) {
	reported := pigo.AssistantMessage{
		API:           pigo.API("openai-responses"),
		Provider:      pigo.Provider("openai"),
		Model:         "gpt-5.4",
		StopReason:    pigo.StopReasonStop,
		UsageReported: true,
		Usage: pigo.Usage{
			Input:       1200,
			Output:      340,
			CacheRead:   900,
			CacheWrite:  150,
			TotalTokens: 1540,
		},
		Content: []pigo.ContentBlock{pigo.TextContent{Text: "done"}},
	}

	got := convertPigoAssistantSnapshot(reported)
	if got.Usage == nil {
		t.Fatal("expected usage to be populated when UsageReported is true")
	}
	want := Usage{
		InputTokens:      1200,
		OutputTokens:     340,
		CacheReadTokens:  900,
		CacheWriteTokens: 150,
		TotalTokens:      1540,
	}
	if *got.Usage != want {
		t.Fatalf("usage = %+v, want %+v", *got.Usage, want)
	}

	unreported := reported
	unreported.UsageReported = false
	gotUnreported := convertPigoAssistantSnapshot(unreported)
	if gotUnreported.Usage != nil {
		t.Fatalf("expected nil usage when UsageReported is false, got %+v", *gotUnreported.Usage)
	}
	raw, err := json.Marshal(gotUnreported)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), `"usage"`) {
		t.Fatalf("expected unreported usage to be omitted from JSON, got %s", raw)
	}

	negative := reported
	negative.Usage.CacheRead = -1
	if gotNegative := convertPigoAssistantSnapshot(negative); gotNegative.Usage != nil {
		t.Fatalf("expected nil usage for negative token count, got %+v", *gotNegative.Usage)
	}
}

func TestRunnerEmitsStandardizedModelStepUsage(t *testing.T) {
	step := 0
	model := StreamFunc(func(_ context.Context, req ModelRequest) (AssistantStream, error) {
		step++
		if step == 1 {
			return &usageTestAssistantStream{
				message: Message{
					Role:       RoleAssistant,
					Provider:   "openai",
					Model:      "gpt-5.4",
					StopReason: StopReasonToolUse,
					ToolCalls:  []ToolCall{{ID: "call-1", Name: "lookup", Arguments: json.RawMessage(`{}`)}},
					Usage: &Usage{
						InputTokens:      800,
						OutputTokens:     50,
						CacheReadTokens:  600,
						CacheWriteTokens: 100,
						TotalTokens:      850,
					},
				},
			}, nil
		}
		return &usageTestAssistantStream{
			message: Message{
				Role:       RoleAssistant,
				StopReason: StopReasonStop,
				Parts:      []Part{NewTextPart("all done")},
				// Omit Usage on step 2 to verify UsageKnown=false and model fallback.
			},
		}, nil
	})

	var finishSteps []*ModelStepUsage
	runner, err := NewRunner(AgentDefinition{
		Name:         "usage-test",
		Model:        model,
		DefaultModel: ModelRef{Provider: "fallback-provider", Model: "fallback-model", ProviderConfig: ProviderConfig{APIKey: "secret-key"}},
		Tools: []ToolDefinition{{
			Name:        "lookup",
			Description: "lookup test",
			Parameters:  map[string]any{"type": "object", "properties": map[string]any{}},
			Execute: func(context.Context, ToolExecutionContext) (ToolResult, error) {
				return ToolResult{Content: []Part{NewTextPart("ok")}}, nil
			},
		}},
		FinishTurn: func(_ context.Context, turn AgentTurnContext) (AgentTurnDecision, error) {
			if turn.StepUsage == nil {
				t.Fatal("FinishTurn missing StepUsage")
			}
			copied := *turn.StepUsage
			finishSteps = append(finishSteps, &copied)
			// Mutating hook StepUsage must not affect emitted events or snapshot.
			turn.StepUsage.InputTokens = 999999
			if turn.Message.Usage != nil {
				turn.Message.Usage.InputTokens = 888888
			}
			return AgentTurnDecision{}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	stream := runner.Run(context.Background(), AgentSnapshot{}, []Message{NewUserTextMessage("hello")})
	defer stream.Close()

	var msgEndSteps []*ModelStepUsage
	var turnEndSteps []*ModelStepUsage
	var runID string
	for event := range stream.Events() {
		if runID == "" && event.RunID != "" {
			runID = event.RunID
		}
		if event.Type == EventMessageEnd && event.ModelResponse {
			msgEndSteps = append(msgEndSteps, event.StepUsage)
		}
		if event.Type == EventTurnEnd {
			turnEndSteps = append(turnEndSteps, event.StepUsage)
		}
	}
	snapshot, err := stream.Wait()
	if err != nil {
		t.Fatal(err)
	}

	if len(msgEndSteps) != 2 || len(turnEndSteps) != 2 || len(finishSteps) != 2 {
		t.Fatalf("steps msg=%d turn=%d finish=%d, want 2 each", len(msgEndSteps), len(turnEndSteps), len(finishSteps))
	}

	first := msgEndSteps[0]
	if first == nil || first.RunID != runID || first.Step != 1 || first.Provider != "openai" || first.Model != "gpt-5.4" ||
		!first.UsageKnown || first.InputTokens != 800 || first.OutputTokens != 50 || first.CacheReadTokens != 600 ||
		first.CacheWriteTokens != 100 || first.TotalTokens != 850 || first.StopReason != StopReasonToolUse || first.Duration < 0 {
		t.Fatalf("unexpected step 1 usage: %+v", first)
	}
	if turnEndSteps[0] == nil || turnEndSteps[0].InputTokens != 800 {
		t.Fatalf("FinishTurn mutation leaked into EventTurnEnd: %+v", turnEndSteps[0])
	}

	second := msgEndSteps[1]
	if second == nil || second.RunID != runID || second.Step != 2 || second.Provider != "fallback-provider" || second.Model != "fallback-model" ||
		second.UsageKnown || second.TotalTokens != 0 || second.StopReason != StopReasonStop || second.Duration < 0 {
		t.Fatalf("unexpected step 2 usage: %+v", second)
	}

	// Verify snapshot assistant message retained detached Usage.
	var foundStep1Usage bool
	for _, msg := range snapshot.Messages {
		if msg.Role == RoleAssistant && msg.Usage != nil {
			if msg.Usage.InputTokens != 800 || msg.Usage.CacheReadTokens != 600 {
				t.Fatalf("snapshot message usage corrupted: %+v", *msg.Usage)
			}
			foundStep1Usage = true
		}
	}
	if !foundStep1Usage {
		t.Fatal("expected step 1 assistant message in snapshot to retain Usage")
	}

	// Verify serialized StepUsage never leaks provider credentials.
	raw, err := json.Marshal(second)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "secret-key") {
		t.Fatalf("StepUsage leaked provider secret: %s", raw)
	}
}

func TestBuildModelStepUsageRejectsNegativeUsage(t *testing.T) {
	msg := Message{
		Role:       RoleAssistant,
		StopReason: StopReasonStop,
		Usage:      &Usage{InputTokens: -5, OutputTokens: 10, TotalTokens: 5},
	}
	step := buildModelStepUsage(context.Background(), 1, ModelRef{Provider: "p", Model: "m"}, msg, -1)
	if step.UsageKnown {
		t.Fatalf("expected UsageKnown=false for negative usage, got %+v", *step)
	}
	if step.Duration != 0 {
		t.Fatalf("expected clamped zero duration, got %v", step.Duration)
	}
}

type usageTestAssistantStream struct {
	message Message
}

func (s *usageTestAssistantStream) Events() <-chan AssistantEvent {
	ch := make(chan AssistantEvent)
	close(ch)
	return ch
}

func (s *usageTestAssistantStream) Wait() (Message, error) { return s.message, nil }
func (s *usageTestAssistantStream) Close() error           { return nil }
