package superagent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"unicode/utf8"
)

// AnalysisPool limits concurrent read-only work across all plans using this
// pool. It is independent of the coordinator's top-level Worker limit.
type AnalysisPool struct {
	slots chan struct{}
}

// NewAnalysisPool creates a shared budget of 1–64 concurrent analyses.
func NewAnalysisPool(parallel int) (*AnalysisPool, error) {
	if parallel < 1 || parallel > 64 {
		return nil, errors.New("superagent: analysis pool requires 1–64 slots")
	}
	return &AnalysisPool{slots: make(chan struct{}, parallel)}, nil
}

// AnalysisPlan describes a fixed list of independent questions. The caller
// retains the questions, authorized evidence and model configuration.
type AnalysisPlan struct {
	Items          int           // 1–64 positions, numbered from zero
	Settled        int           // terminal positions already in Queue at takeover, including failures
	Parallel       int           // 1–64 concurrent items in this plan
	MaxReportBytes int           // combined text, 3 bytes per position to 64 KiB total, zero selects 64 KiB
	Queue          AnalysisQueue // nil runs in memory without restart support
}

// AnalysisResult represents one terminal item. Return a nonempty UTF-8 Answer
// of up to 64 KiB on success, or Failed alone for an isolated failure.
type AnalysisResult struct {
	Answer string
	Failed bool
}

// AnalysisQueue binds one immutable plan to one authorized host execution.
// Claim atomically reserves the next queued position, returning ok=false when
// none remain. Run calls Claim at most Items-Settled times, so queues must not rely
// on a final empty claim. Finish commits one claimed result. Both may be called
// concurrently. Results returns a detached copy of all terminal results in
// plan order, including those committed by an earlier owner. Incomplete plans
// must return an error. Store the exact answer before report truncation.
//
// The host must fence every operation against its current lease and access
// rules. Before resuming, transfer ownership and requeue only interrupted
// read-only claims. Never reissue a terminal position. Cancel the run context
// on lease loss. Do not hold a transaction across an analysis callback.
type AnalysisQueue interface {
	Claim(context.Context) (index int, ok bool, err error)
	Finish(context.Context, int, AnalysisResult) error
	Results(context.Context) ([]AnalysisResult, error)
}

// AnalysisReport keeps each answer at its original zero-based index. Failed
// lists the zero-based indexes of the empty answers. The byte budget is
// divided equally across positions. Truncated indicates a shortened answer.
type AnalysisReport struct {
	Answers   []string
	Failed    []int
	Truncated bool
}

// Run executes a single plan. analyze must be read-only, cancellation-aware
// and safe for concurrent use. Return an error for a plan-wide failure such
// as lost authorization. Returning AnalysisResult{Failed:true} with nil error
// instead lets other items proceed. The host decides whether the resulting
// report (possibly all failures) is sufficient for a final answer.
//
// Run waits for all callbacks to exit, including on cancellation. It never
// retries a callback, opens a journal, calls a tool or publishes an answer.
func (p *AnalysisPool) Run(ctx context.Context, plan AnalysisPlan, analyze func(context.Context, int) (AnalysisResult, error)) (AnalysisReport, error) {
	if p == nil || cap(p.slots) == 0 || ctx == nil || analyze == nil || plan.Items < 1 || plan.Items > 64 || plan.Parallel < 1 || plan.Parallel > 64 {
		return AnalysisReport{}, errors.New("superagent: require an analysis pool, context, 1–64 items, 1–64 workers and callback")
	}
	if plan.Settled < 0 || plan.Settled > plan.Items || plan.Settled > 0 && plan.Queue == nil {
		return AnalysisReport{}, errors.New("superagent: settled positions require a queue and cannot exceed the plan size")
	}
	if plan.MaxReportBytes == 0 {
		plan.MaxReportBytes = maxReportBytes
	}
	if plan.MaxReportBytes < plan.Items*len("…") || plan.MaxReportBytes > maxReportBytes {
		return AnalysisReport{}, errors.New("superagent: analysis report requires at least 3 bytes per item and at most 64 KiB total")
	}
	if err := context.Cause(ctx); err != nil {
		return AnalysisReport{}, err
	}
	queue := plan.Queue
	if queue == nil {
		queue = &memoryAnalysisQueue{results: make([]AnalysisResult, plan.Items)}
	}

	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	claims := make([]analysisClaim, plan.Items)
	// Reserve an attempt before waiting for capacity. Otherwise a finished
	// plan may wait behind unrelated work just to discover an empty queue.
	var remaining atomic.Int32
	pending := plan.Items - plan.Settled
	remaining.Store(int32(pending))
	var workers sync.WaitGroup
	for range min(pending, plan.Parallel, cap(p.slots)) {
		workers.Go(func() {
			for ctx.Err() == nil && remaining.Add(-1) >= 0 {
				// Acquire before claiming, so waiting for the shared budget
				// never leaves an item marked running in durable storage.
				select {
				case <-ctx.Done():
					return
				case p.slots <- struct{}{}:
				}
				more, err := runAnalysisItem(ctx, queue, claims, analyze)
				if err != nil {
					cancel(err)
				}
				<-p.slots
				if err != nil || !more {
					return
				}
			}
		})
	}
	workers.Wait()
	if err := context.Cause(ctx); err != nil {
		return AnalysisReport{}, err
	}
	return collectAnalysis(ctx, queue, claims, plan.MaxReportBytes/plan.Items)
}

type analysisClaim struct {
	seen   atomic.Bool
	result AnalysisResult
}

func runAnalysisItem(ctx context.Context, q AnalysisQueue, claims []analysisClaim, analyze func(context.Context, int) (AnalysisResult, error)) (more bool, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = callbackPanic("analysis item", p)
		}
	}()
	if err = context.Cause(ctx); err != nil {
		return false, err
	}
	i, ok, err := q.Claim(ctx)
	if err != nil || !ok {
		return false, err
	}
	if i < 0 || i >= len(claims) || !claims[i].seen.CompareAndSwap(false, true) {
		return false, errors.New("superagent: invalid or repeated analysis claim")
	}
	if err = context.Cause(ctx); err != nil {
		return false, err
	}
	result, err := analyze(ctx, i)
	if err != nil {
		return false, err
	}
	if !result.valid() {
		return false, fmt.Errorf("superagent: invalid analysis result at index %d", i)
	}
	if err = context.Cause(ctx); err != nil {
		return false, err
	}
	if err := q.Finish(ctx, i, result); err != nil {
		return false, err
	}
	claims[i].result = result
	return true, nil
}

func (r AnalysisResult) valid() bool {
	if r.Failed {
		return r.Answer == ""
	}
	return len(r.Answer) <= maxReportBytes && utf8.ValidString(r.Answer) && !strings.ContainsRune(r.Answer, 0) && strings.TrimSpace(r.Answer) != ""
}

func collectAnalysis(ctx context.Context, q AnalysisQueue, claims []analysisClaim, budget int) (report AnalysisReport, err error) {
	defer func() {
		if p := recover(); p != nil {
			report = AnalysisReport{}
			err = callbackPanic("analysis results", p)
		}
	}()
	results, err := q.Results(ctx)
	if err != nil {
		return AnalysisReport{}, err
	}
	if len(results) != len(claims) {
		return AnalysisReport{}, errors.New("superagent: incomplete analysis results")
	}
	report.Answers = make([]string, len(results))
	for i, r := range results {
		if !r.valid() || (claims[i].seen.Load() && claims[i].result != r) {
			return AnalysisReport{}, fmt.Errorf("superagent: invalid stored analysis at index %d", i)
		}
		if r.Failed {
			report.Failed = append(report.Failed, i)
			continue
		}
		report.Answers[i] = boundedText(r.Answer, budget, "…")
		report.Truncated = report.Truncated || len(r.Answer) > budget
	}
	if err := context.Cause(ctx); err != nil {
		return AnalysisReport{}, err
	}
	return report, nil
}

type memoryAnalysisQueue struct {
	next    atomic.Int32
	results []AnalysisResult
}

func (q *memoryAnalysisQueue) Claim(context.Context) (int, bool, error) {
	i := int(q.next.Add(1)) - 1
	return i, i < len(q.results), nil
}

func (q *memoryAnalysisQueue) Finish(_ context.Context, i int, r AnalysisResult) error {
	// Unique claims have disjoint positions. Results runs only after Wait.
	q.results[i] = r
	return nil
}

func (q *memoryAnalysisQueue) Results(context.Context) ([]AnalysisResult, error) {
	return q.results, nil
}
