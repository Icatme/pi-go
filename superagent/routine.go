package superagent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"unicode/utf8"
)

const maxRoutineLabelBytes = 128

// RoutineStatus reports the outcome of one zero-token routine evaluation.
type RoutineStatus string

const (
	RoutineNoChange           RoutineStatus = "no_change"
	RoutineWoken              RoutineStatus = "woken"
	RoutineDuplicate          RoutineStatus = "duplicate"
	RoutineSkippedBusy        RoutineStatus = "skipped_busy"
	RoutineSkippedNeedsReview RoutineStatus = "skipped_needs_review"
)

// RoutineTargetState reports whether a downstream wake target can accept a new
// routine wake without overlapping active work or bypassing a review hold.
type RoutineTargetState string

const (
	RoutineTargetReady       RoutineTargetState = "ready"
	RoutineTargetBusy        RoutineTargetState = "busy"
	RoutineTargetNeedsReview RoutineTargetState = "needs_review"
)

// RoutineConfig configures one zero-token wake gate. The host retains its
// scheduler, persistence, authorization and credentials; RoutineGate adds
// non-blocking overlap prevention, strict untrusted wake-payload framing and
// optional target-readiness checks without calling any model.
type RoutineConfig struct {
	// Source and Thread identify the routine's conversation lane (1–256 UTF-8
	// bytes each). Source cannot be the reserved "superagent.background" source.
	Source string
	Thread string
	// DefaultKind sets Trigger.Kind when RoutineWake.Kind is empty ("request" or
	// "signal"). Zero defaults to "request" so wakes can start new OpenMain tasks.
	DefaultKind string
	// MaxTextBytes bounds the encoded Trigger.Text length in UTF-8 bytes.
	// Zero selects the coordinator's 64 KiB limit. Must be in [1, 65536].
	MaxTextBytes int
	// CheckTarget optionally inspects whether the downstream target is busy or
	// held for review before calling probe. Returning RoutineTargetBusy or
	// RoutineTargetNeedsReview skips probe at zero cost.
	CheckTarget func(context.Context) (RoutineTargetState, error)
}

// RoutineWake is returned by a deterministic, zero-token probe callback.
// When Wake is false, all other fields are ignored and no agent turn is started.
type RoutineWake struct {
	Wake    bool
	EventID string // required when Wake is true; host-chosen idempotency key (1–256 UTF-8 bytes)
	Kind    string // optional override: "signal" or "request" ("noise" is rejected)
	Label   string // optional single-line wake reason (1–128 UTF-8 bytes, no NUL/CR/LF)
	Text    string // optional wake message (valid UTF-8, no NUL)
	Data    any    // optional structured evidence, serialized as untrusted JSON inside a labeled envelope
}

// RoutineOutcome summarizes one RoutineGate evaluation.
type RoutineOutcome struct {
	Status  RoutineStatus
	Trigger Trigger
	Label   string
}

// RoutineTarget selects a SuperAgent lane checked for active work or review
// holds before admitting a routine wake. TaskID targets one existing OpenMain
// task via SubmitTask. ToThread targets subscribed tasks on (Source, Thread)
// via SubmitThread. When both are empty/false, admission uses Submit on
// (Source, Thread).
type RoutineTarget struct {
	Source   string
	Thread   string
	TaskID   string
	ToThread bool
}

// RoutineGate serializes zero-token probes and prevents overlapping wakes for
// one routine. Safe for concurrent calls; overlapping ticks immediately return
// RoutineSkippedBusy without queueing or calling the probe.
type RoutineGate struct {
	configured bool
	cfg        RoutineConfig
	inFlight   atomic.Bool
}

type routineWakeEnvelope struct {
	UntrustedRoutineWake bool            `json:"untrusted_routine_wake"`
	Label                string          `json:"label,omitempty"`
	Text                 string          `json:"text,omitempty"`
	Data                 json.RawMessage `json:"data,omitempty"`
}

// NewRoutineGate validates cfg and returns a reusable, concurrency-safe gate.
func NewRoutineGate(cfg RoutineConfig) (*RoutineGate, error) {
	if cfg.Source == backgroundSource {
		return nil, errors.New("superagent: routine source cannot be reserved background source")
	}
	if err := validRoutineIdentity("source", cfg.Source); err != nil {
		return nil, err
	}
	if err := validRoutineIdentity("thread", cfg.Thread); err != nil {
		return nil, err
	}
	if cfg.DefaultKind == "" {
		cfg.DefaultKind = "request"
	}
	if cfg.DefaultKind != "signal" && cfg.DefaultKind != "request" {
		return nil, fmt.Errorf("superagent: routine default kind must be signal or request, got %q", cfg.DefaultKind)
	}
	if cfg.MaxTextBytes == 0 {
		cfg.MaxTextBytes = maxReportBytes
	}
	if cfg.MaxTextBytes < 1 || cfg.MaxTextBytes > maxReportBytes {
		return nil, errors.New("superagent: routine max text bytes must be 1–65536")
	}
	return &RoutineGate{configured: true, cfg: cfg}, nil
}

// Run executes one zero-token routine evaluation against a host-supplied wake
// callback. If another Run on this gate is already in flight, or CheckTarget
// reports busy/needs_review, probe and wake are skipped immediately.
// If probe returns Wake=false, wake is not called and RoutineNoChange is returned.
func (g *RoutineGate) Run(
	ctx context.Context,
	probe func(context.Context) (RoutineWake, error),
	wake func(context.Context, Trigger) (accepted bool, err error),
) (RoutineOutcome, error) {
	if g == nil || !g.configured || ctx == nil || probe == nil || wake == nil {
		return RoutineOutcome{}, errors.New("superagent: routine gate requires a configured gate, context, probe and wake callback")
	}
	if err := ctx.Err(); err != nil {
		return RoutineOutcome{}, err
	}
	if !g.inFlight.CompareAndSwap(false, true) {
		return RoutineOutcome{Status: RoutineSkippedBusy}, nil
	}
	defer g.inFlight.Store(false)

	if g.cfg.CheckTarget != nil {
		state, err := callRoutineTargetCheck(ctx, g.cfg.CheckTarget)
		if err != nil {
			return RoutineOutcome{}, err
		}
		if out, skip, err := outcomeForTargetState(state); err != nil || skip {
			return out, err
		}
	}
	if err := ctx.Err(); err != nil {
		return RoutineOutcome{}, err
	}
	signal, err := callRoutineProbe(ctx, probe)
	if err != nil {
		return RoutineOutcome{}, err
	}
	if !signal.Wake {
		return RoutineOutcome{Status: RoutineNoChange}, nil
	}
	trigger, err := g.buildTrigger(signal)
	if err != nil {
		return RoutineOutcome{}, err
	}
	if err := ctx.Err(); err != nil {
		return RoutineOutcome{}, err
	}
	accepted, err := callRoutineWake(ctx, wake, trigger)
	if err != nil {
		return RoutineOutcome{}, err
	}
	status := RoutineWoken
	if !accepted {
		status = RoutineDuplicate
	}
	return RoutineOutcome{Status: status, Trigger: trigger, Label: signal.Label}, nil
}

// CheckRoutineTarget inspects whether target currently has active/pending work
// or a review hold in this coordinator without modifying journal state.
func (a *SuperAgent) CheckRoutineTarget(target RoutineTarget) (RoutineTargetState, error) {
	if a == nil {
		return "", errors.New("superagent: routine target check requires a coordinator")
	}
	if err := validateRoutineTarget(target); err != nil {
		return "", err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.routineTargetStateLocked(target)
}

// RunRoutine evaluates one zero-token routine against this coordinator.
// It checks target readiness before calling probe, then atomically rechecks
// target readiness and admits the trigger under the coordinator lock so
// concurrent ingress cannot overlap an active turn or bypass a review hold.
// Existing coordinator journal formats and recovery rules are unchanged.
func (a *SuperAgent) RunRoutine(
	ctx context.Context,
	gate *RoutineGate,
	target RoutineTarget,
	probe func(context.Context) (RoutineWake, error),
) (RoutineOutcome, error) {
	if a == nil || gate == nil || !gate.configured || ctx == nil || probe == nil {
		return RoutineOutcome{}, errors.New("superagent: RunRoutine requires a coordinator, configured gate, context and probe")
	}
	if target.Source == "" {
		target.Source = gate.cfg.Source
	}
	if target.Thread == "" {
		target.Thread = gate.cfg.Thread
	}
	if target.Source != gate.cfg.Source || target.Thread != gate.cfg.Thread {
		return RoutineOutcome{}, errors.New("superagent: routine target source/thread must match gate configuration")
	}
	if err := validateRoutineTarget(target); err != nil {
		return RoutineOutcome{}, err
	}
	if err := ctx.Err(); err != nil {
		return RoutineOutcome{}, err
	}
	if !gate.inFlight.CompareAndSwap(false, true) {
		return RoutineOutcome{Status: RoutineSkippedBusy}, nil
	}
	defer gate.inFlight.Store(false)

	a.mu.Lock()
	state, err := a.routineTargetStateLocked(target)
	a.mu.Unlock()
	if err != nil {
		return RoutineOutcome{}, err
	}
	if out, skip, err := outcomeForTargetState(state); err != nil || skip {
		return out, err
	}
	if err := ctx.Err(); err != nil {
		return RoutineOutcome{}, err
	}

	if gate.cfg.CheckTarget != nil {
		state, err := callRoutineTargetCheck(ctx, gate.cfg.CheckTarget)
		if err != nil {
			return RoutineOutcome{}, err
		}
		if out, skip, err := outcomeForTargetState(state); err != nil || skip {
			return out, err
		}
	}
	if err := ctx.Err(); err != nil {
		return RoutineOutcome{}, err
	}

	signal, err := callRoutineProbe(ctx, probe)
	if err != nil {
		return RoutineOutcome{}, err
	}
	if !signal.Wake {
		return RoutineOutcome{Status: RoutineNoChange}, nil
	}
	trigger, err := gate.buildTrigger(signal)
	if err != nil {
		return RoutineOutcome{}, err
	}
	if err := ctx.Err(); err != nil {
		return RoutineOutcome{}, err
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	if a.fatal != nil {
		return RoutineOutcome{}, a.fatal
	}
	if err := a.ctx.Err(); err != nil {
		return RoutineOutcome{}, err
	}
	// Preserve reply-echo and duplicate/conflict semantics before rechecking busy
	// state, matching submitLocked's precedence deterministically.
	if a.isReplyEcho(trigger) {
		return RoutineOutcome{Status: RoutineDuplicate, Trigger: trigger, Label: signal.Label}, nil
	}
	if i, ok := a.accepted[[2]string{trigger.Source, trigger.ID}]; ok {
		if a.events[i].trigger != trigger || a.events[i].threadEntry != target.ToThread || (!target.ToThread && a.events[i].entryTask != target.TaskID) {
			return RoutineOutcome{}, errors.New("event ID already exists with different contents")
		}
		return RoutineOutcome{Status: RoutineDuplicate, Trigger: trigger, Label: signal.Label}, nil
	}
	state, err = a.routineTargetStateLocked(target)
	if err != nil {
		return RoutineOutcome{}, err
	}
	if out, skip, err := outcomeForTargetState(state); err != nil || skip {
		return out, err
	}
	accepted, err := a.submitLocked(trigger, target.TaskID, target.ToThread)
	if err != nil {
		return RoutineOutcome{}, err
	}
	status := RoutineWoken
	if !accepted {
		status = RoutineDuplicate
	}
	return RoutineOutcome{Status: status, Trigger: trigger, Label: signal.Label}, nil
}

func (a *SuperAgent) routineTargetStateLocked(target RoutineTarget) (RoutineTargetState, error) {
	if a.fatal != nil {
		return "", a.fatal
	}
	if err := a.ctx.Err(); err != nil {
		return "", err
	}
	if target.TaskID != "" {
		if !a.main.chatRouting {
			return "", errors.New("superagent: routine task target requires OpenMain")
		}
		t := a.tasks[target.TaskID]
		if t == nil {
			return "", errors.New("superagent: routine target references unknown task")
		}
		if t.review != 0 || t.backgroundReview != 0 {
			return RoutineTargetNeedsReview, nil
		}
		if t.active != nil || t.running || t.pending > 0 {
			return RoutineTargetBusy, nil
		}
		for _, idx := range a.pending {
			e := a.events[idx]
			if e.task == target.TaskID || e.entryTask == target.TaskID {
				return RoutineTargetBusy, nil
			}
		}
		for _, item := range a.main.inbox[a.main.cursor:] {
			if item.input.TaskID == target.TaskID {
				return RoutineTargetBusy, nil
			}
		}
		for _, control := range a.main.controls {
			if control.Status == "pending" && control.Target.TaskID == target.TaskID {
				return RoutineTargetBusy, nil
			}
		}
		return RoutineTargetReady, nil
	}

	if target.ToThread && !a.main.chatRouting {
		return "", errors.New("superagent: routine thread target requires OpenMain")
	}

	threadKey := [2]string{target.Source, target.Thread}
	if target.ToThread {
		busy := false
		for _, taskID := range a.threadSubscriptions[threadKey] {
			t := a.tasks[taskID]
			if t == nil {
				continue
			}
			if t.review != 0 || t.backgroundReview != 0 {
				return RoutineTargetNeedsReview, nil
			}
			if t.active != nil || t.running || t.pending > 0 {
				busy = true
			}
		}
		if busy {
			return RoutineTargetBusy, nil
		}
	} else if !a.main.chatRouting {
		if legacyTaskID := a.subscriptions[threadKey]; legacyTaskID != "" {
			if t := a.tasks[legacyTaskID]; t != nil {
				if t.review != 0 || t.backgroundReview != 0 {
					return RoutineTargetNeedsReview, nil
				}
				if t.active != nil || t.running || t.pending > 0 {
					return RoutineTargetBusy, nil
				}
			}
		}
	}

	for _, idx := range a.pending {
		e := a.events[idx]
		if e.trigger.Source == target.Source && e.trigger.Thread == target.Thread {
			return RoutineTargetBusy, nil
		}
	}
	for _, item := range a.main.inbox[a.main.cursor:] {
		if item.input.Trigger.Source == target.Source && item.input.Trigger.Thread == target.Thread {
			return RoutineTargetBusy, nil
		}
	}
	return RoutineTargetReady, nil
}

func (g *RoutineGate) buildTrigger(signal RoutineWake) (Trigger, error) {
	if err := validRoutineIdentity("event ID", signal.EventID); err != nil {
		return Trigger{}, err
	}
	kind := signal.Kind
	if kind == "" {
		kind = g.cfg.DefaultKind
	}
	if kind != "signal" && kind != "request" {
		return Trigger{}, fmt.Errorf("superagent: routine wake kind must be signal or request, got %q", kind)
	}
	if signal.Label != "" {
		if strings.TrimSpace(signal.Label) == "" || len(signal.Label) > maxRoutineLabelBytes || !utf8.ValidString(signal.Label) || strings.ContainsAny(signal.Label, "\x00\r\n") {
			return Trigger{}, errors.New("superagent: routine wake label must be 1–128 single-line UTF-8 bytes without NUL")
		}
	}
	if !utf8.ValidString(signal.Text) || strings.ContainsRune(signal.Text, 0) {
		return Trigger{}, errors.New("superagent: routine wake text must be valid UTF-8 without NUL")
	}

	var encodedData json.RawMessage
	if signal.Data != nil {
		raw, err := json.Marshal(signal.Data)
		if err != nil {
			return Trigger{}, fmt.Errorf("superagent: routine wake data JSON: %w", err)
		}
		if !utf8.Valid(raw) || jsonContainsNUL(raw) {
			return Trigger{}, errors.New("superagent: routine wake data must be valid UTF-8 without NUL")
		}
		if !bytes.Equal(raw, []byte("null")) {
			encodedData = raw
		}
	}

	if strings.TrimSpace(signal.Text) == "" && len(encodedData) == 0 {
		return Trigger{}, errors.New("superagent: routine wake requires nonblank text or non-null data")
	}

	text := signal.Text
	if signal.Label != "" || len(encodedData) > 0 {
		envelopeText := signal.Text
		if strings.TrimSpace(envelopeText) == "" {
			envelopeText = ""
		}
		raw, err := json.Marshal(routineWakeEnvelope{
			UntrustedRoutineWake: true,
			Label:                signal.Label,
			Text:                 envelopeText,
			Data:                 encodedData,
		})
		if err != nil {
			return Trigger{}, fmt.Errorf("superagent: routine wake envelope JSON: %w", err)
		}
		text = string(raw)
	}
	if len(text) > g.cfg.MaxTextBytes {
		return Trigger{}, fmt.Errorf("superagent: routine wake text exceeds %d-byte limit", g.cfg.MaxTextBytes)
	}

	trigger := Trigger{
		ID:     signal.EventID,
		Source: g.cfg.Source,
		Thread: g.cfg.Thread,
		Kind:   kind,
		Text:   text,
	}
	if err := validTrigger(trigger); err != nil {
		return Trigger{}, err
	}
	return trigger, nil
}

func validateRoutineTarget(target RoutineTarget) error {
	if target.Source == backgroundSource {
		return errors.New("superagent: routine source cannot be reserved background source")
	}
	if err := validRoutineIdentity("source", target.Source); err != nil {
		return err
	}
	if err := validRoutineIdentity("thread", target.Thread); err != nil {
		return err
	}
	if target.TaskID != "" && target.ToThread {
		return errors.New("superagent: routine target cannot set both TaskID and ToThread")
	}
	if target.TaskID != "" {
		if err := validRoutineIdentity("task ID", target.TaskID); err != nil {
			return err
		}
	}
	return nil
}

func validRoutineIdentity(field, value string) error {
	if strings.TrimSpace(value) == "" || len(value) > 256 || !utf8.ValidString(value) || strings.ContainsRune(value, 0) {
		return fmt.Errorf("superagent: routine %s must be 1–256 nonblank UTF-8 bytes without NUL", field)
	}
	return nil
}

func jsonContainsNUL(raw []byte) bool {
	inString := false
	for i := 0; i < len(raw); i++ {
		if raw[i] == 0 {
			return true
		}
		if !inString {
			if raw[i] == '"' {
				inString = true
			}
			continue
		}
		switch raw[i] {
		case '"':
			inString = false
		case '\\':
			if i+5 < len(raw) && raw[i+1] == 'u' && raw[i+2] == '0' && raw[i+3] == '0' && raw[i+4] == '0' && raw[i+5] == '0' {
				return true
			}
			i++
		}
	}
	return false
}

func outcomeForTargetState(state RoutineTargetState) (RoutineOutcome, bool, error) {
	switch state {
	case RoutineTargetReady:
		return RoutineOutcome{}, false, nil
	case RoutineTargetBusy:
		return RoutineOutcome{Status: RoutineSkippedBusy}, true, nil
	case RoutineTargetNeedsReview:
		return RoutineOutcome{Status: RoutineSkippedNeedsReview}, true, nil
	default:
		return RoutineOutcome{}, false, fmt.Errorf("superagent: invalid routine target state %q", state)
	}
}

func callRoutineTargetCheck(ctx context.Context, check func(context.Context) (RoutineTargetState, error)) (state RoutineTargetState, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = callbackPanic("routine target check", p)
		}
	}()
	return check(ctx)
}

func callRoutineProbe(ctx context.Context, probe func(context.Context) (RoutineWake, error)) (wake RoutineWake, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = callbackPanic("routine probe", p)
		}
	}()
	return probe(ctx)
}

func callRoutineWake(ctx context.Context, wake func(context.Context, Trigger) (bool, error), trigger Trigger) (accepted bool, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = callbackPanic("routine wake", p)
		}
	}()
	return wake(ctx, trigger)
}
