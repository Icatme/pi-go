package superagent_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/Icatme/pi-go/superagent"
)

func TestRoutineGateValidation(t *testing.T) {
	badConfigs := []superagent.RoutineConfig{
		{Source: "", Thread: "t1"},
		{Source: "   ", Thread: "t1"},
		{Source: "superagent.background", Thread: "t1"},
		{Source: "cron", Thread: ""},
		{Source: "cron", Thread: "bad\x00thread"},
		{Source: "cron", Thread: "t1", DefaultKind: "noise"},
		{Source: "cron", Thread: "t1", MaxTextBytes: -1},
		{Source: "cron", Thread: "t1", MaxTextBytes: 64<<10 + 1},
	}
	for i, cfg := range badConfigs {
		if _, err := superagent.NewRoutineGate(cfg); err == nil {
			t.Fatalf("case %d: expected error for invalid config %+v", i, cfg)
		}
	}

	var unconfigured superagent.RoutineGate
	if _, err := unconfigured.Run(context.Background(), func(context.Context) (superagent.RoutineWake, error) {
		return superagent.RoutineWake{}, nil
	}, func(context.Context, superagent.Trigger) (bool, error) {
		return true, nil
	}); err == nil {
		t.Fatal("expected error for zero-value RoutineGate")
	}
}

func TestRoutineGateZeroTokenNoChangeAndWakeFraming(t *testing.T) {
	gate, err := superagent.NewRoutineGate(superagent.RoutineConfig{
		Source:       "cron",
		Thread:       "trial-watch",
		MaxTextBytes: 512,
	})
	if err != nil {
		t.Fatal(err)
	}

	// No-change probe skips wake completely (0 tokens).
	wakeCalls := 0
	out, err := gate.Run(context.Background(), func(context.Context) (superagent.RoutineWake, error) {
		return superagent.RoutineWake{Wake: false, EventID: "ignored", Text: "ignored"}, nil
	}, func(context.Context, superagent.Trigger) (bool, error) {
		wakeCalls++
		return true, nil
	})
	if err != nil {
		t.Fatalf("no-change run failed: %v", err)
	}
	if out.Status != superagent.RoutineNoChange || wakeCalls != 0 {
		t.Fatalf("unexpected no-change outcome: %+v wakeCalls=%d", out, wakeCalls)
	}

	// Plain-text wake without label or data passes Text cleanly.
	var got superagent.Trigger
	out, err = gate.Run(context.Background(), func(context.Context) (superagent.RoutineWake, error) {
		return superagent.RoutineWake{
			Wake:    true,
			EventID: "edge-1",
			Kind:    "request",
			Text:    "Check expiring accounts.",
		}, nil
	}, func(_ context.Context, tr superagent.Trigger) (bool, error) {
		got = tr
		return true, nil
	})
	if err != nil {
		t.Fatalf("plain wake failed: %v", err)
	}
	if out.Status != superagent.RoutineWoken || got.ID != "edge-1" || got.Kind != "request" || got.Text != "Check expiring accounts." {
		t.Fatalf("unexpected plain wake: out=%+v trigger=%+v", out, got)
	}

	// Labeled structured wake wraps evidence in an explicit untrusted envelope.
	out, err = gate.Run(context.Background(), func(context.Context) (superagent.RoutineWake, error) {
		return superagent.RoutineWake{
			Wake:    true,
			EventID: "edge-2",
			Kind:    "signal",
			Label:   "trial_risk_edge",
			Text:    "2 accounts need follow-up",
			Data: map[string]any{
				"count":    2,
				"literal":  `\u0000`,
				"accounts": []string{"m-1", "m-2"},
			},
		}, nil
	}, func(_ context.Context, tr superagent.Trigger) (bool, error) {
		got = tr
		return false, nil // report duplicate
	})
	if err != nil {
		t.Fatalf("structured wake failed: %v", err)
	}
	if out.Status != superagent.RoutineDuplicate || out.Label != "trial_risk_edge" || got.Kind != "signal" {
		t.Fatalf("unexpected structured duplicate outcome: out=%+v trigger=%+v", out, got)
	}
	var env struct {
		UntrustedRoutineWake bool           `json:"untrusted_routine_wake"`
		Label                string         `json:"label"`
		Text                 string         `json:"text"`
		Data                 map[string]any `json:"data"`
	}
	if err := json.Unmarshal([]byte(got.Text), &env); err != nil {
		t.Fatalf("wake envelope is not valid JSON: %v (%s)", err, got.Text)
	}
	if !env.UntrustedRoutineWake || env.Label != "trial_risk_edge" || env.Data["literal"] != `\u0000` {
		t.Fatalf("unexpected envelope contents: %+v", env)
	}
}

func TestRoutineGateRejectsInvalidWakePayloads(t *testing.T) {
	gate, err := superagent.NewRoutineGate(superagent.RoutineConfig{
		Source:       "cron",
		Thread:       "watch",
		MaxTextBytes: 120,
	})
	if err != nil {
		t.Fatal(err)
	}
	badWakes := []superagent.RoutineWake{
		{Wake: true, EventID: "", Text: "hi"},
		{Wake: true, EventID: "e1", Kind: "noise", Text: "hi"},
		{Wake: true, EventID: "e1", Text: "   "},
		{Wake: true, EventID: "e1", Data: json.RawMessage("null")},
		{Wake: true, EventID: "e1", Label: "bad\nline", Text: "hi"},
		{Wake: true, EventID: "e1", Text: "bad\x00text"},
		{Wake: true, EventID: "e1", Data: map[string]string{"v": "bad\x00value"}},
		{Wake: true, EventID: "e1", Text: strings.Repeat("a", 121)},
	}
	for i, w := range badWakes {
		woke := false
		_, err := gate.Run(context.Background(), func(context.Context) (superagent.RoutineWake, error) {
			return w, nil
		}, func(context.Context, superagent.Trigger) (bool, error) {
			woke = true
			return true, nil
		})
		if err == nil || woke {
			t.Fatalf("case %d: expected rejection without waking (err=%v woke=%v)", i, err, woke)
		}
	}
}

func TestRoutineGateOverlapCheckTargetAndPanicRecovery(t *testing.T) {
	var state atomic.Value
	state.Store(superagent.RoutineTargetReady)

	gate, err := superagent.NewRoutineGate(superagent.RoutineConfig{
		Source: "cron",
		Thread: "overlap",
		CheckTarget: func(context.Context) (superagent.RoutineTargetState, error) {
			return state.Load().(superagent.RoutineTargetState), nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Busy target skips probe completely.
	state.Store(superagent.RoutineTargetBusy)
	probeCalls := 0
	out, err := gate.Run(context.Background(), func(context.Context) (superagent.RoutineWake, error) {
		probeCalls++
		return superagent.RoutineWake{Wake: true, EventID: "e1", Text: "wake"}, nil
	}, func(context.Context, superagent.Trigger) (bool, error) {
		return true, nil
	})
	if err != nil || out.Status != superagent.RoutineSkippedBusy || probeCalls != 0 {
		t.Fatalf("expected busy skip without probe: out=%+v err=%v probeCalls=%d", out, err, probeCalls)
	}

	// Needs-review target skips probe completely.
	state.Store(superagent.RoutineTargetNeedsReview)
	out, err = gate.Run(context.Background(), func(context.Context) (superagent.RoutineWake, error) {
		probeCalls++
		return superagent.RoutineWake{Wake: true, EventID: "e2", Text: "wake"}, nil
	}, func(context.Context, superagent.Trigger) (bool, error) {
		return true, nil
	})
	if err != nil || out.Status != superagent.RoutineSkippedNeedsReview || probeCalls != 0 {
		t.Fatalf("expected review skip without probe: out=%+v err=%v probeCalls=%d", out, err, probeCalls)
	}

	// Concurrent Run on the same gate skips immediately with RoutineSkippedBusy.
	state.Store(superagent.RoutineTargetReady)
	entered := make(chan struct{})
	release := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	var firstOut superagent.RoutineOutcome
	var firstErr error
	go func() {
		defer wg.Done()
		firstOut, firstErr = gate.Run(context.Background(), func(context.Context) (superagent.RoutineWake, error) {
			close(entered)
			<-release
			return superagent.RoutineWake{Wake: false}, nil
		}, func(context.Context, superagent.Trigger) (bool, error) {
			return true, nil
		})
	}()
	<-entered
	secondOut, secondErr := gate.Run(context.Background(), func(context.Context) (superagent.RoutineWake, error) {
		t.Error("overlapping probe should not run")
		return superagent.RoutineWake{}, nil
	}, func(context.Context, superagent.Trigger) (bool, error) {
		return true, nil
	})
	close(release)
	wg.Wait()
	if secondErr != nil || secondOut.Status != superagent.RoutineSkippedBusy {
		t.Fatalf("expected concurrent skip: out=%+v err=%v", secondOut, secondErr)
	}
	if firstErr != nil || firstOut.Status != superagent.RoutineNoChange {
		t.Fatalf("expected first run no_change: out=%+v err=%v", firstOut, firstErr)
	}

	// Panic inside probe converts to error and releases in-flight lock.
	boom := errors.New("probe boom")
	_, err = gate.Run(context.Background(), func(context.Context) (superagent.RoutineWake, error) {
		panic(boom)
	}, func(context.Context, superagent.Trigger) (bool, error) {
		return true, nil
	})
	if !errors.Is(err, boom) {
		t.Fatalf("expected wrapped panic error, got %v", err)
	}
	// Gate remains usable after panic.
	out, err = gate.Run(context.Background(), func(context.Context) (superagent.RoutineWake, error) {
		return superagent.RoutineWake{Wake: false}, nil
	}, func(context.Context, superagent.Trigger) (bool, error) {
		return true, nil
	})
	if err != nil || out.Status != superagent.RoutineNoChange {
		t.Fatalf("gate stuck after panic: out=%+v err=%v", out, err)
	}
}

func TestSuperAgentRunRoutineZeroTokenBusyReviewAndTOCTOU(t *testing.T) {
	ctx := context.Background()
	journal := filepath.Join(t.TempDir(), "routine.jsonl")

	workerStarted := make(chan struct{}, 4)
	releaseWorker := make(chan struct{})
	var workerCalls atomic.Int32
	var mainCalls atomic.Int32
	var failNextWorker atomic.Bool

	sa, err := superagent.OpenMain(ctx, journal, 2,
		func(_ context.Context, job superagent.MainJob) (superagent.MainOutcome, error) {
			mainCalls.Add(1)
			if job.Input.Kind == "user" {
				return superagent.MainOutcome{Decision: superagent.MainDecision{Action: "new"}}, nil
			}
			return superagent.MainOutcome{Decision: superagent.MainDecision{Action: "ignore"}}, nil
		},
		func(wctx context.Context, job superagent.Job) (superagent.Outcome, error) {
			workerCalls.Add(1)
			select {
			case workerStarted <- struct{}{}:
			default:
			}
			select {
			case <-releaseWorker:
			case <-wctx.Done():
				return superagent.Outcome{}, wctx.Err()
			}
			if failNextWorker.Swap(false) {
				return superagent.Outcome{NeedsReview: true, Summary: "needs human check"}, nil
			}
			return superagent.Outcome{Summary: "handled " + job.Trigger.ID}, nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sa.Close() }()

	gate, err := superagent.NewRoutineGate(superagent.RoutineConfig{
		Source: "watch",
		Thread: "crm-trials",
	})
	if err != nil {
		t.Fatal(err)
	}
	target := superagent.RoutineTarget{Source: "watch", Thread: "crm-trials"}

	// 1. No-change probe consumes zero router/worker turns.
	out, err := sa.RunRoutine(ctx, gate, target, func(context.Context) (superagent.RoutineWake, error) {
		return superagent.RoutineWake{Wake: false}, nil
	})
	if err != nil || out.Status != superagent.RoutineNoChange {
		t.Fatalf("expected no_change: out=%+v err=%v", out, err)
	}
	if mainCalls.Load() != 0 || workerCalls.Load() != 0 {
		t.Fatalf("expected 0 model calls on no_change, got main=%d worker=%d", mainCalls.Load(), workerCalls.Load())
	}

	// 2. First wake admits trigger and starts worker; while worker is running, a second tick skips before probe.
	out, err = sa.RunRoutine(ctx, gate, target, func(context.Context) (superagent.RoutineWake, error) {
		return superagent.RoutineWake{
			Wake:    true,
			EventID: "edge-1",
			Label:   "expiring_trials",
			Data:    map[string]int{"expiring": 3},
		}, nil
	})
	if err != nil || out.Status != superagent.RoutineWoken {
		t.Fatalf("expected woken: out=%+v err=%v", out, err)
	}
	<-workerStarted

	state, err := sa.CheckRoutineTarget(target)
	if err != nil || state != superagent.RoutineTargetBusy {
		t.Fatalf("expected busy target while worker runs: state=%q err=%v", state, err)
	}
	probeRan := false
	out, err = sa.RunRoutine(ctx, gate, target, func(context.Context) (superagent.RoutineWake, error) {
		probeRan = true
		return superagent.RoutineWake{Wake: true, EventID: "edge-2", Text: "should not run"}, nil
	})
	if err != nil || out.Status != superagent.RoutineSkippedBusy || probeRan {
		t.Fatalf("expected skipped_busy without probe: out=%+v err=%v probeRan=%v", out, err, probeRan)
	}

	// Finish first turn.
	close(releaseWorker)
	if err := sa.WaitIdle(ctx); err != nil {
		t.Fatal(err)
	}

	// Re-submitting same EventID after settle reports duplicate cleanly.
	out, err = sa.RunRoutine(ctx, gate, target, func(context.Context) (superagent.RoutineWake, error) {
		return superagent.RoutineWake{
			Wake:    true,
			EventID: "edge-1",
			Label:   "expiring_trials",
			Data:    map[string]int{"expiring": 3},
		}, nil
	})
	if err != nil || out.Status != superagent.RoutineDuplicate {
		t.Fatalf("expected duplicate for replayed edge-1: out=%+v err=%v", out, err)
	}

	// Re-submitting same EventID with different payload fails closed.
	if _, err := sa.RunRoutine(ctx, gate, target, func(context.Context) (superagent.RoutineWake, error) {
		return superagent.RoutineWake{
			Wake:    true,
			EventID: "edge-1",
			Label:   "expiring_trials",
			Data:    map[string]int{"expiring": 99},
		}, nil
	}); err == nil {
		t.Fatal("expected error for conflicting duplicate EventID")
	}

	// 3. Task-targeted and ToThread routines skip when task enters needs_review.
	status := sa.Status()
	if len(status.Tasks) != 1 {
		t.Fatalf("expected 1 task, got %+v", status.Tasks)
	}
	taskID := status.Tasks[0].ID
	taskTarget := superagent.RoutineTarget{Source: "watch", Thread: "crm-trials", TaskID: taskID}
	if err := sa.SetThreadSubscription(taskID, "watch", "crm-trials", true); err != nil {
		t.Fatal(err)
	}

	failNextWorker.Store(true)
	out, err = sa.RunRoutine(ctx, gate, taskTarget, func(context.Context) (superagent.RoutineWake, error) {
		return superagent.RoutineWake{Wake: true, EventID: "edge-review-1", Text: "trigger review"}, nil
	})
	if err != nil || out.Status != superagent.RoutineWoken {
		t.Fatalf("expected task wake: out=%+v err=%v", out, err)
	}
	if err := sa.WaitIdle(ctx); err != nil {
		t.Fatal(err)
	}
	probeRan = false
	out, err = sa.RunRoutine(ctx, gate, taskTarget, func(context.Context) (superagent.RoutineWake, error) {
		probeRan = true
		return superagent.RoutineWake{Wake: true, EventID: "edge-review-2", Text: "blocked"}, nil
	})
	if err != nil || out.Status != superagent.RoutineSkippedNeedsReview || probeRan {
		t.Fatalf("expected skipped_needs_review without probe: out=%+v err=%v probeRan=%v", out, err, probeRan)
	}
	threadTarget := superagent.RoutineTarget{Source: "watch", Thread: "crm-trials", ToThread: true}
	out, err = sa.RunRoutine(ctx, gate, threadTarget, func(context.Context) (superagent.RoutineWake, error) {
		probeRan = true
		return superagent.RoutineWake{Wake: true, EventID: "edge-thread-blocked", Text: "blocked"}, nil
	})
	if err != nil || out.Status != superagent.RoutineSkippedNeedsReview || probeRan {
		t.Fatalf("expected ToThread skipped_needs_review without probe: out=%+v err=%v probeRan=%v", out, err, probeRan)
	}

	// 4. TOCTOU protection: if another event slips into the same thread while probe is running,
	// RunRoutine rechecks under lock and skips instead of piling on.
	toctouTarget := superagent.RoutineTarget{Source: "watch", Thread: "toctou-lane"}
	toctouGate, err := superagent.NewRoutineGate(superagent.RoutineConfig{Source: "watch", Thread: "toctou-lane"})
	if err != nil {
		t.Fatal(err)
	}
	out, err = sa.RunRoutine(ctx, toctouGate, toctouTarget, func(context.Context) (superagent.RoutineWake, error) {
		// Simulate external event arriving mid-probe.
		if _, err := sa.Submit(superagent.Trigger{
			ID:     "external-1",
			Source: "watch",
			Thread: "toctou-lane",
			Kind:   "request",
			Text:   "external arrival",
		}); err != nil {
			return superagent.RoutineWake{}, err
		}
		return superagent.RoutineWake{Wake: true, EventID: "routine-late", Text: "late wake"}, nil
	})
	if err != nil || out.Status != superagent.RoutineSkippedBusy {
		t.Fatalf("expected TOCTOU busy skip, got out=%+v err=%v", out, err)
	}
	if err := sa.WaitIdle(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestSuperAgentRunRoutineLegacyOpenAndClosedGuards(t *testing.T) {
	ctx := context.Background()
	journal := filepath.Join(t.TempDir(), "legacy-routine.jsonl")

	sa, err := superagent.Open(ctx, journal, 1,
		func(_ context.Context, _ superagent.Trigger, _ []superagent.TaskInfo) (superagent.Route, error) {
			return superagent.Route{Action: "new"}, nil
		},
		func(_ context.Context, _ superagent.Job) (superagent.Outcome, error) {
			return superagent.Outcome{NeedsReview: true, Summary: "legacy needs review"}, nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	checkCalls := 0
	gate, err := superagent.NewRoutineGate(superagent.RoutineConfig{
		Source: "cron",
		Thread: "legacy-lane",
		CheckTarget: func(context.Context) (superagent.RoutineTargetState, error) {
			checkCalls++
			return superagent.RoutineTargetReady, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Legacy Open rejects OpenMain-only TaskID and ToThread targets before invoking CheckTarget.
	if _, err := sa.RunRoutine(ctx, gate, superagent.RoutineTarget{TaskID: "task-1"}, func(context.Context) (superagent.RoutineWake, error) {
		return superagent.RoutineWake{}, nil
	}); err == nil {
		t.Fatal("expected legacy Open to reject TaskID target")
	}
	if _, err := sa.RunRoutine(ctx, gate, superagent.RoutineTarget{ToThread: true}, func(context.Context) (superagent.RoutineWake, error) {
		return superagent.RoutineWake{}, nil
	}); err == nil {
		t.Fatal("expected legacy Open to reject ToThread target")
	}
	if checkCalls != 0 {
		t.Fatalf("expected CheckTarget not to run on invalid coordinator target, got %d calls", checkCalls)
	}

	// Legacy Open binds thread to task-1; when task-1 enters needs_review, next routine skips before CheckTarget and probe.
	out, err := sa.RunRoutine(ctx, gate, superagent.RoutineTarget{}, func(context.Context) (superagent.RoutineWake, error) {
		return superagent.RoutineWake{
			Wake:    true,
			EventID: "legacy-1",
			Text:    "   ",
			Data:    map[string]int{"alerts": 1},
		}, nil
	})
	if err != nil || out.Status != superagent.RoutineWoken {
		t.Fatalf("expected legacy wake: out=%+v err=%v", out, err)
	}
	if strings.Contains(out.Trigger.Text, `"text"`) {
		t.Fatalf("expected whitespace-only text to be omitted from envelope: %s", out.Trigger.Text)
	}
	if err := sa.WaitIdle(ctx); err != nil {
		t.Fatal(err)
	}

	before := checkCalls
	out, err = sa.RunRoutine(ctx, gate, superagent.RoutineTarget{}, func(context.Context) (superagent.RoutineWake, error) {
		t.Error("probe should not run while legacy subscription is needs_review")
		return superagent.RoutineWake{}, nil
	})
	if err != nil || out.Status != superagent.RoutineSkippedNeedsReview || checkCalls != before {
		t.Fatalf("expected legacy skipped_needs_review without CheckTarget/probe: out=%+v err=%v checkCalls=%d", out, err, checkCalls)
	}

	// Closed coordinator fails closed without running CheckTarget or probe.
	if err := sa.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := sa.RunRoutine(ctx, gate, superagent.RoutineTarget{}, func(context.Context) (superagent.RoutineWake, error) {
		t.Error("probe should not run after coordinator Close")
		return superagent.RoutineWake{}, nil
	}); err == nil || checkCalls != before {
		t.Fatalf("expected closed coordinator error without CheckTarget: err=%v checkCalls=%d", err, checkCalls)
	}

	// Canceled caller context fails fast before CheckTarget/probe.
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := gate.Run(canceled, func(context.Context) (superagent.RoutineWake, error) {
		t.Error("probe should not run on canceled context")
		return superagent.RoutineWake{}, nil
	}, func(context.Context, superagent.Trigger) (bool, error) {
		return true, nil
	}); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}
