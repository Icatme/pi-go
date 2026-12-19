package superagent_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Icatme/pi-go/superagent"
)

func TestServeSSEEventsHeartbeatAndValidation(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/events", nil)
	rec := httptest.NewRecorder()
	err := superagent.ServeSSE(rec, req, superagent.SSEOptions{
		Heartbeat:     15 * time.Millisecond,
		Retry:         2 * time.Second,
		MaxEventBytes: 256,
	}, func(_ context.Context, emit func(superagent.SSEEvent) error) error {
		if err := emit(superagent.SSEEvent{ID: "1", Event: "status", Data: map[string]string{"state": "online"}}); err != nil {
			return err
		}
		time.Sleep(35 * time.Millisecond)
		// Reject invalid event name with newline.
		if err := emit(superagent.SSEEvent{Event: "bad\nevent", Data: "x"}); err == nil {
			t.Error("expected newline event name rejection")
		}
		// Reject oversized payload.
		if err := emit(superagent.SSEEvent{Event: "big", Data: strings.Repeat("a", 300)}); err == nil {
			t.Error("expected oversized event rejection")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("ServeSSE failed: %v", err)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("unexpected Content-Type: %q", ct)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"retry: 2000\n\n",
		"id: 1\nevent: status\ndata: {\"state\":\"online\"}\n\n",
		": keepalive\n\n",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing %q in SSE body:\n%s", want, body)
		}
	}
}

func TestServeTaskProgressSSEStreamsLiveUpdates(t *testing.T) {
	ctx := context.Background()
	started := make(chan struct{})
	release := make(chan struct{})

	sa, err := superagent.OpenMain(ctx, filepath.Join(t.TempDir(), "sse.jsonl"), 1,
		func(_ context.Context, job superagent.MainJob) (superagent.MainOutcome, error) {
			if job.Input.Kind == "user" {
				return superagent.MainOutcome{Decision: superagent.MainDecision{Action: "new"}}, nil
			}
			return superagent.MainOutcome{Decision: superagent.MainDecision{Action: "ignore"}}, nil
		},
		func(wctx context.Context, _ superagent.Job) (superagent.Outcome, error) {
			close(started)
			select {
			case <-release:
			case <-wctx.Done():
				return superagent.Outcome{}, wctx.Err()
			}
			return superagent.Outcome{Summary: "done"}, nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sa.Close() }()

	// Unknown task fails before committing SSE headers.
	badRec := httptest.NewRecorder()
	if err := superagent.ServeTaskProgressSSE(badRec, httptest.NewRequest(http.MethodGet, "/sse", nil), sa, "missing-task", superagent.SSEOptions{}); err == nil {
		t.Fatal("expected error for unknown task")
	}

	if _, err := sa.Submit(superagent.Trigger{ID: "e1", Source: "web", Thread: "th-1", Kind: "request", Text: "go"}); err != nil {
		t.Fatal(err)
	}
	<-started
	taskID := sa.Status().Tasks[0].ID

	streamCtx, cancel := context.WithCancel(ctx)
	req := httptest.NewRequest(http.MethodGet, "/sse", nil).WithContext(streamCtx)
	rec := httptest.NewRecorder()

	done := make(chan error, 1)
	go func() {
		done <- superagent.ServeTaskProgressSSE(rec, req, sa, taskID, superagent.SSEOptions{})
	}()

	close(release)
	if err := sa.WaitIdle(ctx); err != nil {
		t.Fatal(err)
	}
	time.Sleep(30 * time.Millisecond)
	cancel()

	if err := <-done; err != nil {
		t.Fatalf("ServeTaskProgressSSE failed: %v", err)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "event: progress\n") || !strings.Contains(body, `"task_id":"`+taskID+`"`) {
		t.Fatalf("expected progress SSE frames for %s, got:\n%s", taskID, body)
	}
}
