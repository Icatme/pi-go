package superagent

import (
	"bytes"
	"context"
	"encoding/json"
	"hash/maphash"
	"math"
	"sync"

	"github.com/Icatme/pi-go/agent"
)

// ToolCallMetrics counts top-level calls with matching results. Missing or
// mismatched results leave the first outcome unknown. No call IDs, tool names,
// arguments, results or errors are included.
type ToolCallMetrics struct {
	ToolAttempts         uint64
	FirstToolSuccess     *bool
	InvalidArguments     uint64
	RepeatedInvalidCalls uint64 // Excludes parsed-only calls with no comparable wire input.
	InvalidToolResults   uint64
}

// ToolCallObserver observes one run. Its zero value includes every tool.
// Configure optional callbacks before use. Failure reports and snapshots may
// be concurrent. Do not copy the observer after first use.
type ToolCallObserver struct {
	// Exclude can omit host infrastructure calls from the sample.
	Exclude func(name string) bool `json:"-"`
	// MaxArgumentBytes bounds JSON normalization per tool (default 8 KiB).
	// Compare larger, malformed or ambiguous arguments byte for byte.
	MaxArgumentBytes func(name string) int `json:"-"`

	mu           sync.Mutex
	seed         maphash.Seed
	failures     map[uint64]agent.ToolFailureCode
	rejected     map[uint64]bool
	metrics      ToolCallMetrics
	firstMissing bool
}

// ObserveFailure records a host classification before the corresponding
// FinishTurn. Only argument and result rejections of failed calls count.
// Runtime preflight rejections need no separate report.
func (o *ToolCallObserver) ObserveFailure(callID string, code agent.ToolFailureCode) {
	if callID == "" || (code != agent.ToolFailureArgumentInvalid && code != agent.ToolFailureResultRejected) {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.failures == nil {
		o.failures = make(map[uint64]agent.ToolFailureCode)
	}
	o.failures[maphash.String(o.comparisonSeed(), callID)] = code
}

// Random, run-local keys serve diagnostics only. A collision cannot authorize a
// retry, identify an operation or affect execution. Caller holds mu.
func (o *ToolCallObserver) comparisonSeed() maphash.Seed {
	if o.seed == (maphash.Seed{}) {
		o.seed = maphash.MakeSeed()
	}
	return o.seed
}

func (o *ToolCallObserver) rejectedKey(seed maphash.Seed, call agent.ToolCall) uint64 {
	raw := call.Arguments
	limit := 8 << 10
	if o.MaxArgumentBytes != nil {
		limit = o.MaxArgumentBytes(call.Name)
	}
	if ValidToolArguments(raw, limit) {
		var fields map[string]any
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.UseNumber()
		if decoder.Decode(&fields) == nil {
			if data, err := json.Marshal(fields); err == nil {
				raw = data
			}
		}
	}
	var h maphash.Hash
	h.SetSeed(seed)
	h.WriteString(call.Name)
	h.WriteByte(0)
	h.Write(raw)
	return h.Sum64()
}

// FinishTurn is a passive agent.FinishTurnHook. Feed each turn once in order.
// Truncated generations can have synthetic results without any attempted call.
func (o *ToolCallObserver) FinishTurn(_ context.Context, turn agent.AgentTurnContext) (agent.AgentTurnDecision, error) {
	// Only the sequential turn hook updates rejected and firstMissing. Take
	// this turn's failure reports and run host callbacks outside the lock.
	o.mu.Lock()
	failures, metrics, seed := o.failures, o.metrics, o.comparisonSeed()
	o.failures = nil
	o.mu.Unlock()
	if turn.Message.StopReason == agent.StopReasonLength {
		return agent.AgentTurnDecision{}, nil
	}
	for i, call := range turn.Message.ToolCalls {
		if o.Exclude != nil && o.Exclude(call.Name) {
			continue
		}
		var result *agent.ToolResultPayload
		if i < len(turn.ToolResults) {
			result = turn.ToolResults[i].ToolResult
		}
		if result == nil || call.ID == "" || call.Name == "" || result.ToolCallID != call.ID || result.ToolName != call.Name {
			if metrics.ToolAttempts == 0 {
				o.firstMissing = true
			}
			continue
		}
		if result.Provenance == agent.ToolResultProvenanceGenerationFailedUnexecuted ||
			result.Provenance == agent.ToolResultProvenanceSkippedBySteering {
			continue
		}
		if metrics.ToolAttempts == 0 && !o.firstMissing {
			ok := !result.IsError
			metrics.FirstToolSuccess = &ok
		}
		metrics.ToolAttempts++
		if !result.IsError {
			continue
		}
		category := failures[maphash.String(seed, call.ID)]
		switch {
		case IsToolArgumentRejection(result), category == agent.ToolFailureArgumentInvalid:
			metrics.InvalidArguments++
			// A custom model may provide only ParsedArgs. Do not treat
			// different objects as identical empty byte slices or serialize
			// arbitrary host values just to collect telemetry.
			if len(call.Arguments) == 0 && call.ParsedArgs != nil {
				continue
			}
			if o.rejected == nil {
				o.rejected = make(map[uint64]bool)
			}
			key := o.rejectedKey(seed, call)
			if o.rejected[key] {
				metrics.RepeatedInvalidCalls++
			}
			o.rejected[key] = true
		case category == agent.ToolFailureResultRejected, result.Failure != nil && result.Failure.Code == agent.ToolFailureResultRejected:
			metrics.InvalidToolResults++
		}
	}
	o.mu.Lock()
	o.metrics = metrics
	o.mu.Unlock()
	return agent.AgentTurnDecision{}, nil
}

// Snapshot returns a detached copy of the observations so far.
func (o *ToolCallObserver) Snapshot() ToolCallMetrics {
	o.mu.Lock()
	defer o.mu.Unlock()
	m := o.metrics
	if m.FirstToolSuccess != nil {
		ok := *m.FirstToolSuccess
		m.FirstToolSuccess = &ok
	}
	return m
}

// WorkerMetrics summarizes PiWorker progress and settled executor receipts.
// Balanced progress cannot prove complete delivery of an unnumbered stream.
// Completed includes executor errors. Committed counts explicit local reports.
type WorkerMetrics struct {
	Status                  string
	NeedsReview             bool
	ProgressBalanced        bool
	TurnStarts, TurnEnds    uint64
	ToolStarts, ToolEnds    uint64
	Receipts, ChildReceipts uint64
	Completed, Committed    uint64
}

// WorkerObserver collects one PiWorker invocation. Assign NotifyProgress to
// Job.NotifyProgress and call Summary after the worker returns. The zero value
// is ready to use. Progress callbacks must be serialized, as in PiWorker.
type WorkerObserver struct {
	progress WorkerMetrics
	invalid  bool
}

// NotifyProgress accepts the four progress events emitted by PiWorker.
func (o *WorkerObserver) NotifyProgress(kind string) {
	v := &o.progress
	var n *uint64
	switch kind {
	case "turn_start":
		n = &v.TurnStarts
	case "turn_end":
		n = &v.TurnEnds
	case "tool_start":
		n = &v.ToolStarts
	case "tool_end":
		n = &v.ToolEnds
	default:
		o.invalid = true
		return
	}
	if *n == math.MaxUint64 {
		o.invalid = true
		return
	}
	*n++
	if v.TurnEnds > v.TurnStarts || v.ToolEnds > v.ToolStarts {
		o.invalid = true
	}
}

// Summary projects only known statuses and counts. It can be called on a
// partial outcome after an error without exposing transcript or receipt data.
func (o *WorkerObserver) Summary(outcome Outcome) WorkerMetrics {
	w := o.progress
	switch outcome.Status {
	case "completed", "completed_with_tool_errors", "truncated", "waiting_approval":
		w.Status = outcome.Status
	default:
		w.Status = "unknown"
	}
	w.NeedsReview = outcome.NeedsReview
	w.ProgressBalanced = !o.invalid && w.TurnStarts > 0 && w.TurnStarts == w.TurnEnds && w.ToolStarts == w.ToolEnds
	w.Receipts = uint64(len(outcome.Receipts))
	for _, receipt := range outcome.Receipts {
		if receipt.ParentToken != 0 {
			w.ChildReceipts++
		}
		if receipt.Completed {
			w.Completed++
		}
		if receipt.Committed {
			w.Committed++
		}
	}
	return w
}
