package superagent

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/Icatme/pi-go/agent"
)

func receiptGateTurn(name string) agent.AgentTurnContext {
	return agent.AgentTurnContext{
		Message: agent.Message{Role: agent.RoleAssistant, StopReason: agent.StopReasonToolUse, ToolCalls: []agent.ToolCall{{Name: name, ID: "id"}}},
		ToolResults: []agent.Message{{ToolResult: &agent.ToolResultPayload{
			ToolCallID: "id", ToolName: name, Execution: &agent.ToolExecutionInfo{Local: agent.ToolLocalReturned},
		}}},
	}
}

func TestReceiptGateEligibility(t *testing.T) {
	accept := func(*agent.ToolResultPayload) bool { return true }
	for _, reason := range []string{"discovery", "batch", "other", "mismatch", "unexecuted", "no receipt", "unexpected stop"} {
		g := ReceiptGate[string]{Goal: "read", Discovery: "list"}
		turn := receiptGateTurn("read")
		switch reason {
		case "discovery":
			turn = receiptGateTurn("list")
		case "batch":
			turn.Message.ToolCalls = append(turn.Message.ToolCalls, agent.ToolCall{Name: "other"})
		case "other":
			turn = receiptGateTurn("other")
		case "unexpected stop":
			turn = receiptGateTurn("other")
			turn.Message.StopReason = agent.StopReasonStop
		case "mismatch":
			turn.ToolResults[0].ToolResult.ToolCallID = "stale"
		case "unexecuted":
			turn.ToolResults[0].ToolResult.Provenance = agent.ToolResultProvenanceGenerationFailedUnexecuted
		case "no receipt":
			turn.ToolResults[0].ToolResult.Execution = nil
		}
		if end, err := g.Check(t.Context(), turn, accept); err != nil || end {
			t.Fatal(reason, end, err)
		}
		if end, err := g.Check(t.Context(), receiptGateTurn("read"), accept); err != nil || end != (reason == "discovery" || reason == "no receipt") {
			t.Fatal(reason, end, err)
		}
	}
}

func TestReceiptGatePollFailureDiscardsUncommittedInput(t *testing.T) {
	for _, panics := range []bool{false, true} {
		failure := errors.New("poll failed")
		n := 0
		g := ReceiptGate[int]{Goal: "read", PollLimit: 1, Poll: func(context.Context, int) ([]int, error) {
			n++
			if n > 1 {
				return nil, nil
			}
			if panics {
				panic(failure)
			}
			return []int{1}, failure
		}}
		accept := func(*agent.ToolResultPayload) bool { return true }
		if end, err := g.Check(t.Context(), receiptGateTurn("read"), accept); end || !errors.Is(err, failure) {
			t.Fatal(end, err)
		}
		if items, err := g.TakeSteering(t.Context(), 1); err != nil || len(items) != 0 || n != 2 {
			t.Fatal(items, err, n)
		}
		if end, err := g.Check(t.Context(), receiptGateTurn("read"), accept); end || err != nil || n != 2 {
			t.Fatal(end, err, n)
		}
	}
}

func TestReceiptGateChecksSteeringBeforeEnd(t *testing.T) {
	n := 0
	g := ReceiptGate[int]{Goal: "read", PollLimit: 3, Poll: func(context.Context, int) ([]int, error) {
		n++
		return []int{1, 2, 3}, nil
	}}
	turn := receiptGateTurn("read")
	if end, err := g.Check(t.Context(), turn, func(*agent.ToolResultPayload) bool { return false }); err != nil || end || n != 0 {
		t.Fatal("unverified", err)
	}
	accept := func(*agent.ToolResultPayload) bool { return true }
	if end, err := g.Check(t.Context(), turn, accept); err != nil || end || n != 1 {
		t.Fatal(end, err)
	}
	for _, want := range [][]int{{1, 2}, {3}} {
		got, err := g.TakeSteering(t.Context(), 2)
		if err != nil || !slices.Equal(got, want) || n != 1 {
			t.Fatal(got, err)
		}
	}
	if end, err := g.Check(t.Context(), turn, accept); err != nil || end || n != 1 {
		t.Fatal("unexpected shortcut after steering", end, err)
	}
	unavailable := errors.New("unavailable")
	failed := ReceiptGate[int]{Goal: "read", PollLimit: 1, Poll: func(context.Context, int) ([]int, error) { return nil, unavailable }}
	if end, err := failed.Check(t.Context(), turn, accept); end || !errors.Is(err, unavailable) {
		t.Fatal(end, err)
	}
}
