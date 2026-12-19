package superagent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const defaultSSEMaxEventBytes = 64 << 10

// SSEOptions configures a single-channel Server-Sent Events stream.
type SSEOptions struct {
	// Heartbeat writes ": keepalive\n\n" periodically when positive so proxies
	// do not close idle connections. Zero disables heartbeats.
	Heartbeat time.Duration
	// Retry optionally emits an initial SSE retry hint when positive.
	Retry time.Duration
	// MaxEventBytes bounds each JSON-encoded event payload (1–65536, default 65536).
	MaxEventBytes int
}

// SSEEvent is one typed frame emitted over ServeSSE.
type SSEEvent struct {
	// ID is an optional single-line UTF-8 identifier (no CR/LF/NUL).
	ID string
	// Event is the required single-line UTF-8 event type (no CR/LF/NUL).
	Event string
	// Data is marshaled as compact JSON onto a single "data:" line.
	Data any
}

// ServeSSE writes standard HTTP Server-Sent Events headers and invokes stream
// with a concurrency-safe emit callback. It validates streaming support before
// committing headers, serializes heartbeat keepalives with event frames, and
// stops its heartbeat goroutine before returning.
func ServeSSE(
	w http.ResponseWriter,
	r *http.Request,
	opts SSEOptions,
	stream func(ctx context.Context, emit func(SSEEvent) error) error,
) error {
	if w == nil || r == nil || stream == nil {
		return errors.New("superagent: ServeSSE requires response writer, request and stream callback")
	}
	if opts.MaxEventBytes == 0 {
		opts.MaxEventBytes = defaultSSEMaxEventBytes
	}
	if opts.MaxEventBytes < 1 || opts.MaxEventBytes > defaultSSEMaxEventBytes {
		return errors.New("superagent: SSE MaxEventBytes must be 1–65536")
	}
	if opts.Heartbeat < 0 || opts.Retry < 0 {
		return errors.New("superagent: SSE Heartbeat and Retry must be nonnegative")
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		return errors.New("superagent: response writer does not support streaming")
	}

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	h := w.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-cache, no-store, private")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	var mu sync.Mutex
	closed := false
	writeRaw := func(frame []byte) error {
		mu.Lock()
		defer mu.Unlock()
		if closed {
			return context.Canceled
		}
		if _, err := w.Write(frame); err != nil {
			cancel()
			return err
		}
		flusher.Flush()
		return nil
	}

	if opts.Retry > 0 {
		if err := writeRaw([]byte(fmt.Sprintf("retry: %d\n\n", opts.Retry.Milliseconds()))); err != nil {
			return err
		}
	} else {
		flusher.Flush()
	}

	var hbWG sync.WaitGroup
	if opts.Heartbeat > 0 {
		hbWG.Add(1)
		go func() {
			defer hbWG.Done()
			ticker := time.NewTicker(opts.Heartbeat)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					if err := writeRaw([]byte(": keepalive\n\n")); err != nil {
						return
					}
				}
			}
		}()
	}

	emit := func(evt SSEEvent) error {
		frame, err := encodeSSEEvent(evt, opts.MaxEventBytes)
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		return writeRaw(frame)
	}

	err := callSSEStream(ctx, stream, emit)
	cancel()
	mu.Lock()
	closed = true
	mu.Unlock()
	hbWG.Wait()
	return err
}

// ServeTaskProgressSSE bridges SuperAgent.Subscribe directly onto HTTP SSE.
// Subscription validation runs before HTTP 200 headers are committed so
// unknown tasks or closed coordinators return an error to the caller first.
func ServeTaskProgressSSE(w http.ResponseWriter, r *http.Request, a *SuperAgent, taskID string, opts SSEOptions) error {
	if a == nil || w == nil || r == nil {
		return errors.New("superagent: ServeTaskProgressSSE requires coordinator, response writer and request")
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	updates, err := a.Subscribe(ctx, taskID)
	if err != nil {
		return err
	}
	return ServeSSE(w, r.WithContext(ctx), opts, func(streamCtx context.Context, emit func(SSEEvent) error) error {
		for {
			select {
			case <-streamCtx.Done():
				return nil
			case p, ok := <-updates:
				if !ok {
					return nil
				}
				if err := emit(SSEEvent{
					ID:    strconv.FormatUint(p.Sequence, 10),
					Event: "progress",
					Data:  p,
				}); err != nil {
					return err
				}
			}
		}
	})
}

func encodeSSEEvent(evt SSEEvent, maxBytes int) ([]byte, error) {
	if strings.TrimSpace(evt.Event) == "" || len(evt.Event) > 128 || !utf8.ValidString(evt.Event) || strings.ContainsAny(evt.Event, "\r\n\x00") {
		return nil, errors.New("superagent: SSE event name must be 1–128 single-line UTF-8 bytes without NUL")
	}
	if evt.ID != "" && (len(evt.ID) > 256 || !utf8.ValidString(evt.ID) || strings.ContainsAny(evt.ID, "\r\n\x00")) {
		return nil, errors.New("superagent: SSE event ID must be 1–256 single-line UTF-8 bytes without NUL")
	}
	raw, err := json.Marshal(evt.Data)
	if err != nil {
		return nil, fmt.Errorf("superagent: SSE event JSON: %w", err)
	}
	if len(raw) > maxBytes {
		return nil, fmt.Errorf("superagent: SSE event data exceeds %d-byte limit", maxBytes)
	}
	var b strings.Builder
	if evt.ID != "" {
		b.WriteString("id: ")
		b.WriteString(evt.ID)
		b.WriteByte('\n')
	}
	b.WriteString("event: ")
	b.WriteString(evt.Event)
	b.WriteByte('\n')
	b.WriteString("data: ")
	b.Write(raw)
	b.WriteString("\n\n")
	return []byte(b.String()), nil
}

func callSSEStream(ctx context.Context, stream func(context.Context, func(SSEEvent) error) error, emit func(SSEEvent) error) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = callbackPanic("sse stream", p)
		}
	}()
	return stream(ctx, emit)
}
