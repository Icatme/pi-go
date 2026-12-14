package superagent_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/Icatme/pi-go/superagent"
)

func analysisPool(t *testing.T, limit int) *superagent.AnalysisPool {
	t.Helper()
	p, err := superagent.NewAnalysisPool(limit)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestAnalysisPoolRefillsAndPreservesPositions(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := analysisPool(t, 6)
		started := make(chan int, 32)
		release := make(chan struct{})
		var report superagent.AnalysisReport
		var err error
		go func() {
			report, err = p.Run(t.Context(), superagent.AnalysisPlan{Items: 32, Parallel: 3}, func(ctx context.Context, i int) (superagent.AnalysisResult, error) {
				started <- i
				<-release
				if i == 3 {
					return superagent.AnalysisResult{Failed: true}, nil
				}
				return superagent.AnalysisResult{Answer: fmt.Sprint(i)}, nil
			})
		}()
		synctest.Wait()
		if len(started) != 3 {
			t.Fatalf("started %d items", len(started))
		}
		first := []int{<-started, <-started, <-started}
		slices.Sort(first)
		if !slices.Equal(first, []int{0, 1, 2}) {
			t.Fatal(first)
		}
		release <- struct{}{}
		synctest.Wait()
		if len(started) != 1 || <-started != 3 {
			t.Fatal("one free slot must start exactly the fourth item")
		}
		close(release)
		synctest.Wait()
		if err != nil || len(report.Answers) != 32 || !slices.Equal(report.Failed, []int{3}) || report.Truncated {
			t.Fatal(report, err)
		}
		for i, s := range report.Answers {
			if (i == 3 && s != "") || (i != 3 && s != fmt.Sprint(i)) {
				t.Fatalf("answer %d: %q", i, s)
			}
		}
	})
}

type analysisQueue struct {
	claim   func(context.Context) (int, bool, error)
	finish  func(context.Context, int, superagent.AnalysisResult) error
	results func(context.Context) ([]superagent.AnalysisResult, error)
}

func (q analysisQueue) Claim(ctx context.Context) (int, bool, error) { return q.claim(ctx) }
func (q analysisQueue) Finish(ctx context.Context, i int, r superagent.AnalysisResult) error {
	return q.finish(ctx, i, r)
}
func (q analysisQueue) Results(ctx context.Context) ([]superagent.AnalysisResult, error) {
	return q.results(ctx)
}

func TestAnalysisPoolWaitBeforeClaimAndDrainOnCancel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := analysisPool(t, 2)
		ctx, cancel := context.WithCancelCause(t.Context())
		lost := errors.New("lease revoked")
		release := make(chan struct{})
		var claimed, finished atomic.Int32
		q := analysisQueue{
			claim:  func(context.Context) (int, bool, error) { return int(claimed.Add(1)) - 1, true, nil },
			finish: func(context.Context, int, superagent.AnalysisResult) error { finished.Add(1); return nil },
		}
		done := make(chan error, 2)
		go func() {
			_, err := p.Run(ctx, superagent.AnalysisPlan{Items: 4, Parallel: 2, Queue: q}, func(ctx context.Context, i int) (superagent.AnalysisResult, error) {
				<-release // Simulate a callback which is slow to exit.
				return superagent.AnalysisResult{Answer: "late"}, nil
			})
			done <- err
		}()
		synctest.Wait()
		if claimed.Load() != 2 {
			t.Fatal("pool not full")
		}
		wait, stop := context.WithCancel(t.Context())
		go func() {
			_, err := p.Run(wait, superagent.AnalysisPlan{Items: 1, Parallel: 1, Queue: q}, analysisAnswer)
			done <- err
		}()
		cancel(lost)
		synctest.Wait()
		if len(done) != 0 || claimed.Load() != 2 {
			t.Fatal("released a live slot or claimed without capacity")
		}
		stop()
		synctest.Wait()
		if len(done) != 1 || !errors.Is(<-done, context.Canceled) {
			t.Fatal("waiting plan did not cancel independently")
		}
		close(release)
		synctest.Wait()
		if len(done) != 1 || !errors.Is(<-done, lost) || finished.Load() != 0 || claimed.Load() != 2 {
			t.Fatal("published late work or lost cause")
		}
		if _, err := p.Run(t.Context(), superagent.AnalysisPlan{Items: 2, Parallel: 2}, analysisAnswer); err != nil {
			t.Fatal(err)
		}
	})
}

func analysisAnswer(_ context.Context, i int) (superagent.AnalysisResult, error) {
	return superagent.AnalysisResult{Answer: fmt.Sprint(i)}, nil
}

func TestAnalysisPoolDoesNotWaitForAnotherSlotAfterFinalClaim(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := analysisPool(t, 1)
		releaseFirst, releaseSecond := make(chan struct{}), make(chan struct{})
		first, second := make(chan error, 1), make(chan error, 1)
		var claims int
		q := completedAnalysisQueue([]superagent.AnalysisResult{{Answer: "0"}})
		q.claim = func(context.Context) (int, bool, error) {
			claims++
			return 0, claims == 1, nil
		}
		q.finish = func(context.Context, int, superagent.AnalysisResult) error { return nil }
		run := func(queue superagent.AnalysisQueue, release <-chan struct{}, done chan<- error) {
			_, err := p.Run(t.Context(), superagent.AnalysisPlan{Items: 1, Parallel: 1, Queue: queue}, func(ctx context.Context, i int) (superagent.AnalysisResult, error) {
				<-release
				return analysisAnswer(ctx, i)
			})
			done <- err
		}
		go run(q, releaseFirst, first)
		synctest.Wait()
		go run(nil, releaseSecond, second)
		synctest.Wait()
		close(releaseFirst)
		synctest.Wait()
		finished := len(first) == 1
		close(releaseSecond)
		if err, other := <-first, <-second; !finished || err != nil || other != nil || claims != 1 {
			t.Fatal("extra wait or claim after completing the plan", finished, claims, err, other)
		}
	})
}

func TestAnalysisPoolRejectsDuplicateWithinClaimBudget(t *testing.T) {
	q := completedAnalysisQueue([]superagent.AnalysisResult{{Answer: "0"}, {Answer: "1"}})
	q.claim = func(context.Context) (int, bool, error) { return 0, true, nil }
	q.finish = func(context.Context, int, superagent.AnalysisResult) error { return nil }
	var calls int
	_, err := analysisPool(t, 1).Run(t.Context(), superagent.AnalysisPlan{Items: 2, Parallel: 1, Queue: q}, func(ctx context.Context, i int) (superagent.AnalysisResult, error) {
		calls++
		return analysisAnswer(ctx, i)
	})
	if err == nil || calls != 1 {
		t.Fatal("duplicate claim reached the callback", calls, err)
	}
}

func TestAnalysisPoolRestoresOnlyPendingPositions(t *testing.T) {
	stored := []superagent.AnalysisResult{{Answer: "earlier"}, {Failed: true}, {}, {Answer: "other"}}
	pending := true
	q := analysisQueue{
		claim: func(context.Context) (int, bool, error) {
			if !pending {
				return 0, false, errors.New("waited for a slot after the last pending position")
			}
			pending = false
			return 2, true, nil
		},
		finish: func(_ context.Context, i int, r superagent.AnalysisResult) error {
			if i != 2 || r.Answer != "2" {
				return errors.New("wrong position")
			}
			stored[i] = r
			return nil
		},
		results: func(context.Context) ([]superagent.AnalysisResult, error) { return stored, nil },
	}
	// A new owner can also reopen while only synthesis is outstanding.
	for _, settled := range []int{3, 4} {
		report, err := analysisPool(t, 1).Run(t.Context(), superagent.AnalysisPlan{Items: 4, Settled: settled, Parallel: 1, Queue: q}, analysisAnswer)
		if err != nil || !slices.Equal(report.Answers, []string{"earlier", "", "2", "other"}) || !slices.Equal(report.Failed, []int{1}) {
			t.Fatal(report, err)
		}
	}
}

func TestAnalysisPoolFatalErrorCancelsSiblings(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		denied := errors.New("source withdrawn")
		var calls atomic.Int32
		started := make(chan struct{})
		report, err := analysisPool(t, 2).Run(t.Context(), superagent.AnalysisPlan{Items: 9, Parallel: 2}, func(ctx context.Context, i int) (superagent.AnalysisResult, error) {
			calls.Add(1)
			if i == 0 {
				<-started
				return superagent.AnalysisResult{}, denied
			}
			close(started)
			<-ctx.Done()
			return superagent.AnalysisResult{}, ctx.Err()
		})
		if !errors.Is(err, denied) || report.Answers != nil || calls.Load() != 2 {
			t.Fatal(report, err, calls.Load())
		}
	})
}

func TestAnalysisPoolRejectsUnsafeQueueAndCallbackResults(t *testing.T) {
	p := analysisPool(t, 1)
	lost := errors.New("unknown commit")
	fail := func(context.Context, int) (superagent.AnalysisResult, error) { panic(lost) }
	claim := func(context.Context) (int, bool, error) { return 0, true, nil }
	finish := func(context.Context, int, superagent.AnalysisResult) error { return nil }
	var next int
	changed := completedAnalysisQueue([]superagent.AnalysisResult{{Answer: "wrong item"}})
	changed.claim = func(context.Context) (int, bool, error) { next++; return 0, next == 1, nil }
	changed.finish = finish
	for _, tc := range []struct {
		name    string
		queue   superagent.AnalysisQueue
		analyze func(context.Context, int) (superagent.AnalysisResult, error)
		cause   error
	}{
		{"invalid position", analysisQueue{claim: func(context.Context) (int, bool, error) { return 1, true, nil }}, analysisAnswer, nil},
		{"changed result", changed, analysisAnswer, nil},
		{"claim failure", analysisQueue{claim: func(context.Context) (int, bool, error) { return 0, false, lost }}, analysisAnswer, lost},
		{"commit failure", analysisQueue{claim: claim, finish: func(context.Context, int, superagent.AnalysisResult) error { return lost }}, analysisAnswer, lost},
		{"missing item", completedAnalysisQueue(nil), analysisAnswer, nil},
		{"missing answer", completedAnalysisQueue([]superagent.AnalysisResult{{}}), analysisAnswer, nil},
		{"stored failure with text", completedAnalysisQueue([]superagent.AnalysisResult{{Failed: true, Answer: "secret"}}), analysisAnswer, nil},
		{"store panic", analysisQueue{claim: func(context.Context) (int, bool, error) { panic(lost) }}, analysisAnswer, lost},
		{"result panic", analysisQueue{claim: noAnalysisClaim, results: func(context.Context) ([]superagent.AnalysisResult, error) { panic(lost) }}, analysisAnswer, lost},
		{"callback panic", nil, fail, lost},
		{"invalid text", nil, func(context.Context, int) (superagent.AnalysisResult, error) {
			return superagent.AnalysisResult{Answer: "\xff"}, nil
		}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			report, err := p.Run(t.Context(), superagent.AnalysisPlan{Items: 1, Parallel: 1, Queue: tc.queue}, func(ctx context.Context, i int) (superagent.AnalysisResult, error) {
				calls++
				return tc.analyze(ctx, i)
			})
			if err == nil || tc.cause != nil && !errors.Is(err, tc.cause) || report.Answers != nil || calls > 1 || strings.Contains(err.Error(), "secret") {
				t.Fatal(report, err, calls)
			}
		})
	}
}

func noAnalysisClaim(context.Context) (int, bool, error) { return 0, false, nil }

func completedAnalysisQueue(items []superagent.AnalysisResult) analysisQueue {
	return analysisQueue{claim: noAnalysisClaim, results: func(context.Context) ([]superagent.AnalysisResult, error) { return items, nil }}
}

func TestAnalysisPoolLimitsAndUTF8(t *testing.T) {
	for _, limit := range []int{0, -1, 65} {
		if _, err := superagent.NewAnalysisPool(limit); err == nil {
			t.Fatal(limit)
		}
	}
	p := analysisPool(t, 2)
	for _, plan := range []superagent.AnalysisPlan{
		{}, {Items: 65, Parallel: 1}, {Items: 1, Parallel: 65},
		{Items: 2, Parallel: 1, Settled: 1},
		{Items: 2, Parallel: 1, Settled: -1, Queue: analysisQueue{}},
		{Items: 2, Parallel: 1, Settled: 3, Queue: analysisQueue{}},
		{Items: 2, Parallel: 1, MaxReportBytes: 5},
		{Items: 1, Parallel: 1, MaxReportBytes: 65537},
	} {
		if _, err := p.Run(t.Context(), plan, analysisAnswer); err == nil {
			t.Fatal(plan)
		}
	}
	report, err := p.Run(t.Context(), superagent.AnalysisPlan{Items: 2, Parallel: 2, MaxReportBytes: 14}, func(_ context.Context, i int) (superagent.AnalysisResult, error) {
		return superagent.AnalysisResult{Answer: []string{"客户列表", "1234567"}[i]}, nil
	})
	if err != nil || !report.Truncated || !slices.Equal(report.Answers, []string{"客…", "1234567"}) {
		t.Fatal(report, err)
	}
}
