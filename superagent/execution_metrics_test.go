package superagent

import (
	"encoding/json"
	"math"
	"strings"
	"sync"
	"testing"

	"github.com/Icatme/pi-go/agent"
)

func observedToolTurn(id, name, args string, failed bool) agent.AgentTurnContext {
	call := agent.ToolCall{ID: id, Name: name, Arguments: json.RawMessage(args)}
	result := &agent.ToolResultPayload{ToolName: name, ToolCallID: id, IsError: failed}
	return agent.AgentTurnContext{
		Message:     agent.Message{ToolCalls: []agent.ToolCall{call}, StopReason: agent.StopReasonToolUse},
		ToolResults: []agent.Message{{ToolResult: result}},
	}
}

func TestToolCallObserverRejections(t *testing.T) {
	o := &ToolCallObserver{
		Exclude: func(name string) bool { return name == "excluded" },
		MaxArgumentBytes: func(name string) int {
			if name == "tiny" {
				return 3
			}
			return 256
		},
	}
	observe := func(turn agent.AgentTurnContext) {
		t.Helper()
		if decision, err := o.FinishTurn(t.Context(), turn); err != nil || decision.Action != "" {
			t.Fatal(decision, err)
		}
	}
	observe(observedToolTurn("one", "excluded", "{}", false))
	rejected := observedToolTurn("two", "private-name", `{"x":9007199254740992,"y":"private-value"}`, true)
	r := rejected.ToolResults[0].ToolResult
	r.Failure = &agent.ToolFailure{Code: agent.ToolFailureArgumentInvalid}
	r.Execution = &agent.ToolExecutionInfo{Local: agent.ToolLocalNotStarted, Remote: agent.ToolRemoteNotDispatched}
	observe(rejected)
	// A rejected result may reuse an ID from a prior turn. Only the current
	// turn's host classifications apply. Canonical numbers retain precision.
	for _, example := range []struct{ name, args string }{
		{"private-name", `{ "y":"private-value", "x":9007199254740992 }`},
		{"private-name", `{"x":9007199254740993,"y":"private-value"}`},
		{"private-name", `{"x":1,"x":9007199254740992,"y":"private-value"}`},
		{"another", `{"x":9007199254740992,"y":"private-value"}`},
		{"tiny", `{"x":1}`}, {"tiny", `{ "x":1 }`},
	} {
		o.ObserveFailure("private-id", agent.ToolFailureArgumentInvalid)
		observe(observedToolTurn("private-id", example.name, example.args, true))
	}
	observe(observedToolTurn("private-id", "private-name", "{}", true))
	o.ObserveFailure("private-id", agent.ToolFailureResultRejected)
	observe(observedToolTurn("private-id", "private-name", "{}", true))
	m := o.Snapshot()
	if m.ToolAttempts != 9 || m.FirstToolSuccess == nil || *m.FirstToolSuccess || m.InvalidArguments != 7 || m.RepeatedInvalidCalls != 1 || m.InvalidToolResults != 1 {
		t.Fatal(m)
	}
	*m.FirstToolSuccess = true
	if *o.Snapshot().FirstToolSuccess {
		t.Fatal("mutated snapshot modified observer")
	}
	if data, err := json.Marshal([]any{o, m}); err != nil || strings.Contains(string(data), "private") {
		t.Fatal("observation exposed request data", err)
	}
}

func TestToolCallObserverParsedOnlyCalls(t *testing.T) {
	var o ToolCallObserver
	for i, id := range []string{"one", "two"} {
		turn := observedToolTurn(id, "read", "", true)
		turn.Message.ToolCalls[0].ParsedArgs = map[string]any{"x": i}
		o.ObserveFailure(id, agent.ToolFailureArgumentInvalid)
		_, _ = o.FinishTurn(t.Context(), turn)
	}
	if m := o.Snapshot(); m.InvalidArguments != 2 || m.RepeatedInvalidCalls != 0 {
		t.Fatal(m)
	}
}

func TestToolCallObserverFirstResult(t *testing.T) {
	for _, mode := range []string{"length", "aborted", "missing", "mismatch"} {
		t.Run(mode, func(t *testing.T) {
			var o ToolCallObserver
			turn := observedToolTurn("one", "read", "{}", true)
			switch mode {
			case "length":
				turn.Message.StopReason = agent.StopReasonLength
			case "aborted":
				turn.Message.StopReason = agent.StopReasonAborted
				turn.ToolResults[0].ToolResult.Provenance = agent.ToolResultProvenanceGenerationFailedUnexecuted
			case "missing":
				turn.ToolResults = nil
			case "mismatch":
				turn.ToolResults[0].ToolResult.ToolCallID = "another"
			}
			_, _ = o.FinishTurn(t.Context(), turn)
			if m := o.Snapshot(); m.ToolAttempts != 0 || m.FirstToolSuccess != nil {
				t.Fatal(m)
			}
			_, _ = o.FinishTurn(t.Context(), observedToolTurn("two", "read", "{}", false))
			m := o.Snapshot()
			known := mode == "length" || mode == "aborted"
			if m.ToolAttempts != 1 || (m.FirstToolSuccess != nil) != known || known && !*m.FirstToolSuccess {
				t.Fatal(m)
			}
		})
	}
}

func TestToolCallObserverParallelReports(t *testing.T) {
	var o ToolCallObserver
	var turn agent.AgentTurnContext
	var wg sync.WaitGroup
	for _, id := range []string{"a", "b", "c", "d"} {
		one := observedToolTurn(id, "read", "{}", true)
		turn.Message.ToolCalls = append(turn.Message.ToolCalls, one.Message.ToolCalls...)
		turn.ToolResults = append(turn.ToolResults, one.ToolResults...)
		wg.Go(func() {
			o.ObserveFailure(id, agent.ToolFailureArgumentInvalid)
			o.Snapshot()
		})
	}
	wg.Wait()
	_, _ = o.FinishTurn(t.Context(), turn)
	if m := o.Snapshot(); m.InvalidArguments != 4 || m.RepeatedInvalidCalls != 3 {
		t.Fatal(m)
	}
}

func TestWorkerObserverSummary(t *testing.T) {
	var o WorkerObserver
	for _, kind := range []string{"turn_start", "tool_start", "tool_end", "turn_end"} {
		o.NotifyProgress(kind)
	}
	outcome := Outcome{Status: "completed_with_tool_errors", NeedsReview: true, Summary: "private text", Receipts: []ToolReceipt{
		{CallID: "private id", Completed: true, Committed: true},
		{ParentToken: 1, ToolName: "private tool", Completed: true},
		{ParentToken: 1},
	}}
	m := o.Summary(outcome)
	if m.Status != outcome.Status || !m.ProgressBalanced || !m.NeedsReview || m.Receipts != 3 || m.ChildReceipts != 2 || m.Completed != 2 || m.Committed != 1 || o.Summary(outcome) != m {
		t.Fatal(m)
	}
	outcome.Status = "private"
	if data, err := json.Marshal(o.Summary(outcome)); err != nil || strings.Contains(string(data), "private") {
		t.Fatal("sensitive outcome leaked", err)
	}
	for _, events := range [][]string{nil, {"turn_start"}, {"tool_end", "tool_start", "turn_start", "turn_end"}, {"turn_start", "unknown", "turn_end"}} {
		var partial WorkerObserver
		for _, e := range events {
			partial.NotifyProgress(e)
		}
		if partial.Summary(outcome).ProgressBalanced {
			t.Fatal(events)
		}
	}
	o.progress.ToolStarts = math.MaxUint64
	o.NotifyProgress("tool_start")
	if !o.invalid || o.Summary(outcome).ToolStarts != math.MaxUint64 {
		t.Fatal("overflow unmarked")
	}
}
