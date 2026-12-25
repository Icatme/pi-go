package agent

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/Icatme/pi-go/internal/receiptcapture"
)

// LoopHooks customize runtime behavior between turns.
// Queue getters must observe ctx and own their queue acceptance/rollback policy.
// Results returned after cancellation are not accepted into the transcript;
// the engine cannot undo side effects performed inside a host getter.
type LoopHooks struct {
	Journal             RunJournal
	ResolveDefinition   func(context.Context, AgentDefinition, AgentSnapshot) (AgentDefinition, error)
	GetSteeringMessages func(context.Context) ([]Message, error)
	GetFollowUpMessages func(context.Context) ([]Message, error)
	ToolGate            ToolGateHook
	refreshModelState   func(*AgentSnapshot) AgentDefinition
}

// Engine executes agent turns against a mutable snapshot.
type Engine struct{}

type loopRuntimeState struct {
	turnEnded bool
}

type loopExecutionState struct {
	receipts        bool
	firstTurn       bool
	turn            int
	completedTurn   *PrepareNextTurnContext
	prepareNextTurn PrepareNextTurnHook
	durable         *loopDurableState
}

type loopDurableState struct {
	messages               []Message
	systemPrompt           string
	model                  ModelRef
	requestedThinkingLevel ThinkingLevel
	thinkingLevel          ThinkingLevel
}

type engineRunError struct {
	cause       error
	newMessages []Message
	turnEnded   bool
}

func (e *engineRunError) Error() string { return e.cause.Error() }
func (e *engineRunError) Unwrap() error { return e.cause }

func wrapEngineRunError(err error, newMessages []Message, turnEnded bool) error {
	if err == nil {
		return nil
	}
	return &engineRunError{cause: err, newMessages: cloneMessages(newMessages), turnEnded: turnEnded}
}

func engineRunErrorContext(err error) ([]Message, bool) {
	var runErr *engineRunError
	if !errors.As(err, &runErr) {
		return nil, false
	}
	return cloneMessages(runErr.newMessages), runErr.turnEnded
}

// NewEngine creates a new stateless runtime engine.
func NewEngine() *Engine {
	return &Engine{}
}

// Run appends prompts and executes turns until the agent stops.
func (e *Engine) Run(ctx context.Context, definition AgentDefinition, snapshot *AgentSnapshot, prompts []Message, emit EventSink) (out *AgentSnapshot, err error) {
	return e.RunWithHooks(ctx, definition, snapshot, prompts, emit, LoopHooks{})
}

// RunWithHooks appends prompts and executes turns with runtime hooks.
func (e *Engine) RunWithHooks(ctx context.Context, definition AgentDefinition, snapshot *AgentSnapshot, prompts []Message, emit EventSink, hooks LoopHooks) (out *AgentSnapshot, err error) {
	return e.runWithHooks(receiptcapture.Block(ctx), definition, snapshot, prompts, emit, hooks, false)
}

func (e *Engine) runWithHooks(ctx context.Context, definition AgentDefinition, snapshot *AgentSnapshot, prompts []Message, emit EventSink, hooks LoopHooks, receipts bool) (out *AgentSnapshot, err error) {
	ctx = newToolInvocationContext(ctx)
	if hasPendingToolState(snapshot) {
		return nil, ErrPendingToolCallsRequireResume
	}
	if len(prompts) == 0 {
		return nil, ErrNoPromptMessages
	}

	definition, err = definition.Validate()
	if err != nil {
		return nil, err
	}

	next := cloneSnapshotPtr(snapshot)
	definition = initializeThinkingState(definition, next)
	initializeSystemTranscript(definition, next, hooks.Journal != nil)
	runtimeState := &loopRuntimeState{}
	var newMessages []Message
	started := false
	defer func() {
		if !started || err == nil || hooks.ToolGate == nil {
			return
		}
		if !runtimeState.turnEnded && !isToolCallsSuspended(err) {
			emitEvent(emit, AgentEvent{Type: EventTurnEnd})
			runtimeState.turnEnded = true
		}
		emitEvent(emit, AgentEvent{Type: EventAgentEnd, Messages: cloneMessages(newMessages), Err: err})
	}()

	emitEvent(emit, AgentEvent{Type: EventAgentStart})
	started = true
	emitEvent(emit, AgentEvent{Type: EventTurnStart})
	normalized := normalizeMessages(prompts)
	newMessages = cloneMessages(normalized)
	next.Messages = append(next.Messages, normalized...)
	for i := range normalized {
		msg := cloneMessage(normalized[i])
		emitEvent(emit, AgentEvent{Type: EventMessageStart, Message: &msg})
		emitEvent(emit, AgentEvent{Type: EventMessageEnd, Message: &msg})
	}

	initialPending, err := dequeueHookMessages(ctx, hooks.GetSteeringMessages)
	if err != nil {
		next.Error = err.Error()
		err = wrapEngineRunError(err, newMessages, false)
		return next, err
	}
	next, newMessages, err = e.runLoop(ctx, definition, next, emit, hooks, initialPending, normalized, runtimeState, loopExecutionState{firstTurn: true, turn: 1, receipts: receipts})
	if err != nil {
		err = wrapEngineRunError(err, newMessages, runtimeState.turnEnded)
		return next, err
	}
	emitEvent(emit, AgentEvent{Type: EventAgentEnd, Messages: cloneMessages(newMessages)})
	return next, nil
}

// Continue executes turns from the existing snapshot without appending prompts.
func (e *Engine) Continue(ctx context.Context, definition AgentDefinition, snapshot *AgentSnapshot, emit EventSink) (out *AgentSnapshot, err error) {
	return e.ContinueWithHooks(ctx, definition, snapshot, emit, LoopHooks{})
}

// ContinueWithHooks executes turns from the existing snapshot with runtime hooks.
func (e *Engine) ContinueWithHooks(ctx context.Context, definition AgentDefinition, snapshot *AgentSnapshot, emit EventSink, hooks LoopHooks) (out *AgentSnapshot, err error) {
	ctx = receiptcapture.Block(ctx)
	ctx = newToolInvocationContext(ctx)
	definition, err = definition.Validate()
	if err != nil {
		return nil, err
	}

	next := cloneSnapshotPtr(snapshot)
	definition = initializeThinkingState(definition, next)
	if hasPendingToolState(next) {
		return nil, ErrPendingToolCallsRequireResume
	}
	if !hasNonSystemMessages(next.Messages) {
		return nil, ErrNoMessagesToContinue
	}
	if tail := next.Messages[len(next.Messages)-1]; tail.Role == RoleAssistant {
		return nil, ErrCannotContinueFromAssistant
	}
	initializeSystemTranscript(definition, next, hooks.Journal != nil)

	runtimeState := &loopRuntimeState{}
	var newMessages []Message
	started := false
	defer func() {
		if !started || err == nil || hooks.ToolGate == nil {
			return
		}
		if !runtimeState.turnEnded && !isToolCallsSuspended(err) {
			emitEvent(emit, AgentEvent{Type: EventTurnEnd})
			runtimeState.turnEnded = true
		}
		emitEvent(emit, AgentEvent{Type: EventAgentEnd, Messages: cloneMessages(newMessages), Err: err})
	}()

	emitEvent(emit, AgentEvent{Type: EventAgentStart})
	started = true
	emitEvent(emit, AgentEvent{Type: EventTurnStart})

	initialPending, err := dequeueHookMessages(ctx, hooks.GetSteeringMessages)
	if err != nil {
		next.Error = err.Error()
		err = wrapEngineRunError(err, nil, false)
		return next, err
	}

	next, newMessages, err = e.runLoop(ctx, definition, next, emit, hooks, initialPending, nil, runtimeState, loopExecutionState{firstTurn: true, turn: 1})
	if err != nil {
		err = wrapEngineRunError(err, newMessages, runtimeState.turnEnded)
		return next, err
	}
	emitEvent(emit, AgentEvent{Type: EventAgentEnd, Messages: cloneMessages(newMessages)})
	return next, nil
}

// ResumePendingToolCallsWithHooks resumes the exact tool-call batch recorded in
// snapshot without appending a duplicate assistant message. The batch is
// resolved and preflighted again against the current definition and hooks.
func (e *Engine) ResumePendingToolCallsWithHooks(ctx context.Context, definition AgentDefinition, snapshot *AgentSnapshot, emit EventSink, hooks LoopHooks) (out *AgentSnapshot, err error) {
	return e.resumePendingToolCallsWithHooks(receiptcapture.Block(ctx), definition, snapshot, emit, hooks, false)
}

func (e *Engine) resumePendingToolCallsWithHooks(ctx context.Context, definition AgentDefinition, snapshot *AgentSnapshot, emit EventSink, hooks LoopHooks, receipts bool) (out *AgentSnapshot, err error) {
	if hooks.Journal != nil {
		return snapshot, errors.New("run journal: pending calls require host reconciliation; automatic resume is unsupported")
	}
	ctx = newToolInvocationContext(ctx)
	if hooks.ToolGate == nil {
		return nil, ErrToolGateRequired
	}
	definition, err = definition.Validate()
	if err != nil {
		return nil, err
	}

	next := cloneSnapshotPtr(snapshot)
	definition = initializeThinkingState(definition, next)
	initializeSystemTranscript(definition, next, hooks.Journal != nil)
	assistant, err := validatePendingToolBatch(*next)
	if err != nil {
		return nil, err
	}
	pendingTurn, err := pendingToolTurn(*next)
	if err != nil {
		return nil, err
	}
	originalSystemPrompt := next.SystemPrompt
	originalModel := cloneModelRef(next.Model)
	originalPendingToolCalls := clonePendingToolCalls(next.PendingToolCalls)
	originalPendingToolControl := clonePendingToolControl(next.PendingToolControl)

	runtimeState := &loopRuntimeState{}
	var newMessages []Message
	started := false
	pendingBatchCommitted := false
	defer func() {
		if !started {
			return
		}
		if pendingBatchCommitted && err != nil && !runtimeState.turnEnded && !isToolCallsSuspended(err) {
			emitEvent(emit, AgentEvent{Type: EventTurnEnd})
			runtimeState.turnEnded = true
		}
		emitEvent(emit, AgentEvent{Type: EventAgentEnd, Messages: cloneMessages(newMessages), Err: err})
	}()

	emitEvent(emit, AgentEvent{Type: EventAgentStart})
	started = true

	resolutionSnapshot := cloneSnapshotValue(*next)
	clearPendingToolControlState(&resolutionSnapshot)
	resolvedDefinition, resolveErr := resolveLoopDefinition(ctx, hooks, definition, resolutionSnapshot)
	if resolveErr != nil {
		next.Error = resolveErr.Error()
		err = wrapEngineRunError(resolveErr, nil, false)
		return next, err
	}
	tools, resolveErr := resolvedDefinition.ResolveTools(ctx, resolutionSnapshot)
	if resolveErr != nil {
		next.Error = resolveErr.Error()
		err = wrapEngineRunError(resolveErr, nil, false)
		return next, err
	}

	toolBatch, batchErr := e.executeToolCalls(ctx, resolvedDefinition, next, assistant, tools, emit, hooks.ToolGate)
	newMessages = append(newMessages, cloneMessages(toolBatch.messages)...)
	if isToolCallsSuspended(batchErr) {
		setPendingToolControlState(next, pendingTurn, assistant)
		next.Error = ""
		err = wrapEngineRunError(batchErr, newMessages, false)
		return next, err
	}
	batchCommitted := len(toolBatch.messages) == len(assistant.ToolCalls)
	if !batchCommitted {
		next.PendingToolCalls = clonePendingToolCalls(originalPendingToolCalls)
		next.PendingToolControl = clonePendingToolControl(originalPendingToolControl)
		if batchErr == nil {
			batchErr = errors.New("agent: pending tool batch did not commit all results")
		}
		next.Error = batchErr.Error()
		err = wrapEngineRunError(batchErr, newMessages, false)
		return next, err
	}
	pendingBatchCommitted = true

	clearPendingToolControlState(next)

	turnContext := AgentTurnContext{
		Message:     cloneMessage(assistant),
		ToolResults: cloneMessages(toolBatch.messages),
		Context:     buildAgentContext(resolvedDefinition, *next, tools),
		NewMessages: cloneMessages(newMessages),
	}
	durable := &loopDurableState{
		messages:               cloneMessages(next.Messages),
		systemPrompt:           originalSystemPrompt,
		model:                  originalModel,
		requestedThinkingLevel: next.RequestedThinkingLevel,
		thinkingLevel:          next.ThinkingLevel,
	}

	decision, finishErr := finishAgentTurn(ctx, resolvedDefinition, turnContext, emit, runtimeState)
	if batchErr != nil || finishErr != nil {
		finishErr = errors.Join(batchErr, finishErr)
		restoreLoopDurable(next, durable)
		next.Error = finishErr.Error()
		return next, wrapEngineRunError(finishErr, newMessages, true)
	}
	if decision.Action == TurnActionEnd || (toolBatch.terminate && decision.Action != TurnActionContinue) {
		restoreLoopDurable(next, durable)
		next.Error = ""
		return next, nil
	}

	pendingMessages, dequeueErr := dequeueHookMessages(ctx, hooks.GetSteeringMessages)
	if dequeueErr != nil {
		restoreLoopDurable(next, durable)
		next.Error = dequeueErr.Error()
		err = wrapEngineRunError(dequeueErr, newMessages, true)
		return next, err
	}
	runtimeState.turnEnded = true
	next, newMessages, batchErr = e.runLoop(ctx, definition, next, emit, hooks, pendingMessages, newMessages, runtimeState, loopExecutionState{
		receipts:        receipts,
		firstTurn:       false,
		turn:            pendingTurn + 1,
		completedTurn:   &turnContext,
		prepareNextTurn: resolvedDefinition.PrepareNextTurn,
		durable:         durable,
	})
	if batchErr != nil {
		err = wrapEngineRunError(batchErr, newMessages, runtimeState.turnEnded)
		return next, err
	}
	return next, nil
}

func hasPendingToolState(snapshot *AgentSnapshot) bool {
	return snapshot != nil && (len(snapshot.PendingToolCalls) > 0 || snapshot.PendingToolControl != nil)
}

func hasNonSystemMessages(messages []Message) bool {
	for _, message := range messages {
		if message.Role != RoleSystem {
			return true
		}
	}
	return false
}

// ValidatePendingToolState verifies that snapshot contains one intact,
// resumable assistant tool-call batch without executing hooks or tools.
func ValidatePendingToolState(snapshot AgentSnapshot) error {
	_, err := validatePendingToolBatch(snapshot)
	return err
}

func validatePendingToolBatch(snapshot AgentSnapshot) (Message, error) {
	if snapshot.PendingToolControl == nil {
		return Message{}, ErrPendingToolControlRequired
	}
	pendingTurn, err := pendingToolTurn(snapshot)
	if err != nil {
		return Message{}, err
	}
	if len(snapshot.Messages) == 0 {
		return Message{}, errors.New("agent: cannot resume pending tool calls without messages")
	}
	assistant := snapshot.Messages[len(snapshot.Messages)-1]
	if assistant.Role != RoleAssistant || len(assistant.ToolCalls) == 0 {
		return Message{}, errors.New("agent: pending tool calls require an assistant tail with tool calls")
	}
	if isErrorAssistantMessage(assistant) || assistant.StopReason == StopReasonLength {
		return Message{}, errors.New("agent: cannot resume tool calls from an incomplete or failed assistant message")
	}
	if err := validateNormalizedToolCallIDs(assistant.ToolCalls); err != nil {
		return Message{}, err
	}
	if len(snapshot.PendingToolCalls) != len(assistant.ToolCalls) {
		return Message{}, errors.New("agent: pending tool calls do not match assistant tool calls")
	}
	for i, call := range assistant.ToolCalls {
		pending := snapshot.PendingToolCalls[i]
		if pending.ToolCallID != call.ID || pending.OriginalToolCallID != call.OriginalID || pending.ToolName != call.Name {
			return Message{}, fmt.Errorf("agent: pending tool call %d does not match assistant tool call", i)
		}
	}
	if snapshot.PendingToolControl != nil {
		expectedBinding, err := pendingToolBindingDigest(assistant, pendingTurn)
		if err != nil {
			return Message{}, err
		}
		if snapshot.PendingToolControl.Binding == "" || snapshot.PendingToolControl.Binding != expectedBinding {
			return Message{}, errors.New("agent: pending assistant tool-call binding does not match")
		}
	}
	return cloneMessage(assistant), nil
}

func validateNormalizedToolCallIDs(calls []ToolCall) error {
	seenIDs := make(map[string]struct{}, len(calls))
	for i, call := range calls {
		normalizedID := strings.TrimSpace(call.ID)
		if normalizedID == "" {
			return fmt.Errorf("agent: assistant tool call %d has an empty normalized id", i)
		}
		if _, exists := seenIDs[normalizedID]; exists {
			return fmt.Errorf("agent: assistant tool call %d repeats normalized id %q", i, normalizedID)
		}
		seenIDs[normalizedID] = struct{}{}
	}
	return nil
}

func restoreLoopDurable(snapshot *AgentSnapshot, durable *loopDurableState) {
	if snapshot == nil || durable == nil {
		return
	}
	snapshot.Messages = cloneMessages(durable.messages)
	snapshot.SystemPrompt = durable.systemPrompt
	snapshot.Model = cloneModelRef(durable.model)
	snapshot.RequestedThinkingLevel = durable.requestedThinkingLevel
	snapshot.ThinkingLevel = durable.thinkingLevel
}

func pendingToolTurn(snapshot AgentSnapshot) (int, error) {
	if snapshot.PendingToolControl == nil {
		return 1, nil
	}
	if snapshot.PendingToolControl.Turn <= 0 {
		return 0, errors.New("agent: pending tool turn metadata is invalid")
	}
	return snapshot.PendingToolControl.Turn, nil
}

func setPendingToolControlState(snapshot *AgentSnapshot, turn int, assistant Message) {
	binding, _ := pendingToolBindingDigest(assistant, turn)
	snapshot.PendingToolControl = &PendingToolControl{Turn: turn, Binding: binding}
}

func clearPendingToolControlState(snapshot *AgentSnapshot) {
	snapshot.PendingToolControl = nil
}

// validatePendingToolArguments checks durability before any gate or executor
// runs. Canonicalization and hashing are only needed when creating or checking
// the binding of an actually suspended batch.
func validatePendingToolArguments(assistant Message) error {
	for i, call := range assistant.ToolCalls {
		if len(call.Arguments) > 0 && !json.Valid(call.Arguments) {
			return fmt.Errorf("agent: assistant tool call %d has invalid raw arguments: invalid JSON", i)
		}
		parsed, err := json.Marshal(call.ParsedArgs)
		if err != nil {
			return fmt.Errorf("agent: assistant tool call %d has non-durable parsed arguments: %w", i, err)
		}
		if !json.Valid(parsed) {
			return fmt.Errorf("agent: assistant tool call %d has non-durable parsed arguments: invalid JSON", i)
		}
	}
	return nil
}

func pendingToolBindingDigest(assistant Message, turn int) (string, error) {
	type callBinding struct {
		Index            int    `json:"index"`
		ID               string `json:"id"`
		OriginalID       string `json:"original_id"`
		Name             string `json:"name"`
		Namespace        string `json:"namespace,omitempty"`
		RawPresent       bool   `json:"raw_present"`
		Arguments        string `json:"arguments"`
		ParsedArgs       string `json:"parsed_args"`
		ThoughtSignature string `json:"thought_signature"`
	}
	bindings := make([]callBinding, 0, len(assistant.ToolCalls))
	for i, call := range assistant.ToolCalls {
		canonicalArguments, err := canonicalRawToolArguments(call.Arguments)
		if err != nil {
			return "", fmt.Errorf("agent: assistant tool call %d has invalid raw arguments: %w", i, err)
		}
		parsedArgs, err := canonicalJSONValue(call.ParsedArgs)
		if err != nil {
			return "", fmt.Errorf("agent: assistant tool call %d has non-durable parsed arguments: %w", i, err)
		}
		bindings = append(bindings, callBinding{
			Index:            i,
			ID:               call.ID,
			OriginalID:       call.OriginalID,
			Name:             call.Name,
			Namespace:        call.Namespace,
			RawPresent:       len(call.Arguments) > 0,
			Arguments:        canonicalArguments,
			ParsedArgs:       parsedArgs,
			ThoughtSignature: call.ThoughtSignature,
		})
	}
	payload, err := json.Marshal(struct {
		Domain string        `json:"domain"`
		Turn   int           `json:"turn"`
		Calls  []callBinding `json:"calls"`
	}{Domain: "pi-go.agent.pending-tools.v1", Turn: turn, Calls: bindings})
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256(payload)), nil
}

func canonicalRawToolArguments(arguments json.RawMessage) (string, error) {
	if len(arguments) == 0 {
		return "{}", nil
	}
	decoder := json.NewDecoder(bytes.NewReader(arguments))
	decoder.UseNumber()
	var parsed any
	if err := decoder.Decode(&parsed); err != nil {
		return "", err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		if err == nil {
			return "", errors.New("multiple JSON argument values")
		}
		return "", err
	}
	canonical, err := json.Marshal(parsed)
	if err != nil {
		return "", err
	}
	return string(canonical), nil
}

func canonicalJSONValue(value any) (string, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.UseNumber()
	var decoded any
	if err := decoder.Decode(&decoded); err != nil {
		return "", err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		if err == nil {
			return "", errors.New("multiple JSON values")
		}
		return "", err
	}
	canonical, err := json.Marshal(decoded)
	if err != nil {
		return "", err
	}
	return string(canonical), nil
}

func isToolCallsSuspended(err error) bool {
	var suspended *ToolCallsSuspendedError
	return errors.As(err, &suspended)
}

func (e *Engine) runLoop(ctx context.Context, definition AgentDefinition, snapshot *AgentSnapshot, emit EventSink, hooks LoopHooks, pendingMessages []Message, initialNewMessages []Message, runtimeState *loopRuntimeState, executionState loopExecutionState) (next *AgentSnapshot, newMessages []Message, err error) {
	ctx = withReceiptJournal(ctx, hooks.Journal, executionState.receipts)
	firstTurn := executionState.firstTurn
	turn := executionState.turn
	if turn <= 0 {
		turn = 1
	}
	var overrides turnOverrides
	runStartedAt := time.Now()
	var cumulativeTotalTokens, cumulativeInputTokens int64
	failedToolCalls := make(map[string]int)
	var identicalToolCalls identicalToolCallTracker
	lastCompletedTurn := executionState.completedTurn
	explicitContinuation := false
	prepareNextTurn := executionState.prepareNextTurn
	newMessages = cloneMessages(initialNewMessages)
	transcript := cloneMessages(snapshot.Messages)
	originalSystemPrompt := snapshot.SystemPrompt
	originalModel := cloneModelRef(snapshot.Model)
	originalRequestedThinking := snapshot.RequestedThinkingLevel
	originalThinking := snapshot.ThinkingLevel
	if executionState.durable != nil {
		transcript = cloneMessages(executionState.durable.messages)
		originalSystemPrompt = executionState.durable.systemPrompt
		originalModel = cloneModelRef(executionState.durable.model)
		originalRequestedThinking = executionState.durable.requestedThinkingLevel
		originalThinking = executionState.durable.thinkingLevel
	}
	defer func() {
		// Queue reads transfer ownership to this invocation, even if preparation
		// fails before the next turn starts. Keep accepted input out of temporary
		// provider context and include it in the invocation's final message window.
		appended := appendMessagesWithEvents(snapshot, pendingMessages, emit)
		newMessages = append(newMessages, appended...)
		transcript = append(transcript, cloneMessages(appended)...)
		snapshot.Messages = transcript
		snapshot.SystemPrompt = originalSystemPrompt
		if GetCurrentSystemMessage(transcript) != nil {
			snapshot.SystemPrompt = GetCurrentSystemPrompt(transcript)
		}
		snapshot.Model = originalModel
		snapshot.RequestedThinkingLevel = originalRequestedThinking
		snapshot.ThinkingLevel = originalThinking
	}()

	for {
		hasMoreToolCalls := true

		for hasMoreToolCalls || len(pendingMessages) > 0 {
			if definition.MaxTurns > 0 && turn > definition.MaxTurns {
				err := fmt.Errorf("%w: %d", ErrMaxTurnsExceeded, definition.MaxTurns)
				snapshot.Error = err.Error()
				return snapshot, newMessages, err
			}
			if err := checkRunLimits(definition.RunLimits, runStartedAt, cumulativeTotalTokens, cumulativeInputTokens); err != nil {
				snapshot.Error = err.Error()
				return snapshot, newMessages, err
			}
			if lastCompletedTurn != nil {
				if err := ctx.Err(); err != nil {
					snapshot.Error = err.Error()
					return snapshot, newMessages, err
				}
				if prepareNextTurn != nil {
					update, err := prepareNextTurn(ctx, *lastCompletedTurn)
					if err != nil {
						snapshot.Error = err.Error()
						return snapshot, newMessages, err
					}
					if update != nil {
						overrides.merge(update, snapshot)
					}
				}
				if err := ctx.Err(); err != nil {
					snapshot.Error = err.Error()
					return snapshot, newMessages, err
				}
				if len(pendingMessages) == 0 {
					var err error
					pendingMessages, err = dequeueHookMessages(ctx, hooks.GetSteeringMessages)
					if err != nil {
						snapshot.Error = err.Error()
						return snapshot, newMessages, err
					}
				}
			}
			explicitContinuation = false
			wasFirstTurn := firstTurn
			if !wasFirstTurn {
				emitEvent(emit, AgentEvent{Type: EventTurnStart})
			}
			runtimeState.turnEnded = false
			firstTurn = false
			if !wasFirstTurn && len(pendingMessages) > 0 {
				identicalToolCalls.reset()
			}
			appended := appendMessagesWithEvents(snapshot, pendingMessages, emit)
			newMessages = append(newMessages, appended...)
			transcript = append(transcript, cloneMessages(appended)...)
			pendingMessages = nil

			currentDefinition := definition
			if hooks.refreshModelState != nil {
				currentDefinition = hooks.refreshModelState(snapshot)
				originalModel = cloneModelRef(snapshot.Model)
				originalRequestedThinking = snapshot.RequestedThinkingLevel
				originalThinking = snapshot.ThinkingLevel
			}
			resolvedDefinition, err := resolveLoopDefinition(ctx, hooks, currentDefinition, *snapshot)
			if err != nil {
				snapshot.Error = err.Error()
				return snapshot, newMessages, err
			}
			resolvedDefinition = overrides.apply(resolvedDefinition, snapshot)
			updateThinkingState(resolvedDefinition, snapshot)
			requestTools, prepareErr := resolvedDefinition.ResolveTools(ctx, *snapshot)
			if prepareErr != nil {
				snapshot.Error = prepareErr.Error()
				return snapshot, newMessages, prepareErr
			}
			toolChanges := toolStateChanges(transcript, requestTools)
			if overrides.context == nil && (len(toolChanges.ToolsAdded) > 0 || len(toolChanges.ToolsRemoved) > 0) {
				declared := appendMessagesWithEvents(snapshot, []Message{NewSystemMessage(toolChanges)}, emit)
				newMessages = append(newMessages, declared...)
				transcript = append(transcript, cloneMessages(declared)...)
			}
			if overrides.context == nil && overrides.systemPrompt == nil && GetCurrentSystemMessage(snapshot.Messages) != nil {
				snapshot.SystemPrompt = GetCurrentSystemPrompt(snapshot.Messages)
			}
			if resolvedDefinition.PrepareRequest != nil {
				update, prepareErr := resolvedDefinition.PrepareRequest(ctx, PrepareRequestContext{
					Context:       buildAgentContext(resolvedDefinition, *snapshot, requestTools),
					Model:         effectiveModelRef(*snapshot, resolvedDefinition),
					ThinkingLevel: snapshot.ThinkingLevel,
				})
				if prepareErr != nil {
					snapshot.Error = prepareErr.Error()
					return snapshot, newMessages, prepareErr
				}
				if update != nil {
					overrides.merge(update, snapshot)
					resolvedDefinition = overrides.apply(resolvedDefinition, snapshot)
					updateThinkingState(resolvedDefinition, snapshot)
					if update.Context != nil {
						requestTools = cloneTools(update.Context.Tools)
					}
				}
				if prepareErr = ctx.Err(); prepareErr != nil {
					snapshot.Error = prepareErr.Error()
					return snapshot, newMessages, prepareErr
				}
			}
			if prepareErr = validateToolDefinitions(requestTools); prepareErr != nil {
				snapshot.Error = prepareErr.Error()
				return snapshot, newMessages, prepareErr
			}

			if err := recordJournal(ctx, transcript, false); err != nil {
				snapshot.Error = err.Error()
				return snapshot, newMessages, err
			}
			assistantMessage, tools, stepUsage, err := e.generateAssistantStep(ctx, resolvedDefinition, snapshot, requestTools, turn, emit)
			if err != nil {
				snapshot.Error = err.Error()
				return snapshot, newMessages, err
			}
			if stepUsage != nil && stepUsage.UsageKnown {
				cumulativeTotalTokens = saturatingAddInt64(cumulativeTotalTokens, stepUsage.TotalTokens)
				cumulativeInputTokens = saturatingAddInt64(cumulativeInputTokens, stepUsage.InputTokens)
			}
			newMessages = append(newMessages, cloneMessage(assistantMessage))
			transcript = append(transcript, cloneMessage(assistantMessage))

			if isErrorAssistantMessage(assistantMessage) {
				reason := "tool call was not executed because assistant generation failed"
				if assistantMessage.StopReason == StopReasonAborted {
					reason = "tool call was not executed because the operation was aborted"
				}
				toolBatch := e.failUnexecutedToolCalls(snapshot, assistantMessage.ToolCalls, reason, emit)
				newMessages = append(newMessages, cloneMessages(toolBatch.messages)...)
				transcript = append(transcript, cloneMessages(toolBatch.messages)...)
				if err := recordJournal(context.WithoutCancel(ctx), transcript, false); err != nil {
					snapshot.Error = err.Error()
					return snapshot, newMessages, err
				}
				_, finishErr := finishAgentTurn(ctx, resolvedDefinition, AgentTurnContext{
					Message: cloneMessage(assistantMessage), ToolResults: cloneMessages(toolBatch.messages),
					Context: buildAgentContext(resolvedDefinition, *snapshot, tools), NewMessages: cloneMessages(newMessages),
					StepUsage: cloneModelStepUsage(stepUsage),
				}, emit, runtimeState)
				snapshot.Error = assistantMessage.ErrorMessage
				if finishErr != nil {
					snapshot.Error = finishErr.Error()
					return snapshot, newMessages, finishErr
				}
				return snapshot, newMessages, nil
			}

			// Once a message is observed, retain it even if cancellation arrives
			// as the stream closes. Tool preflight will finalize calls as canceled
			// without dispatching them, using the ordinary execution path.
			if err := recordJournal(context.WithoutCancel(ctx), transcript, len(assistantMessage.ToolCalls) > 0); err != nil {
				snapshot.Error = err.Error()
				return snapshot, newMessages, err
			}

			var (
				toolBatch      executedToolBatch
				preSteeredUsed bool
			)
			if assistantMessage.StopReason == StopReasonLength && len(assistantMessage.ToolCalls) > 0 {
				toolBatch = e.failTruncatedToolCalls(snapshot, assistantMessage.ToolCalls, emit)
			} else if resolvedDefinition.SteerBeforeToolDispatch && hooks.GetSteeringMessages != nil && len(assistantMessage.ToolCalls) > 0 {
				preSteered, steerErr := dequeueHookMessages(ctx, hooks.GetSteeringMessages)
				if steerErr != nil {
					snapshot.Error = steerErr.Error()
					return snapshot, newMessages, steerErr
				}
				if len(preSteered) > 0 {
					// Transfer ownership immediately so early returns (journal error,
					// FinishTurn error/TurnActionEnd, etc.) preserve dequeued input via defer.
					pendingMessages = preSteered
					preSteeredUsed = true
					toolBatch = e.skipToolCallsForSteering(snapshot, assistantMessage.ToolCalls, emit)
				} else {
					toolBatch, err = e.executeToolCalls(ctx, resolvedDefinition, snapshot, assistantMessage, tools, emit, hooks.ToolGate)
				}
			} else {
				toolBatch, err = e.executeToolCalls(ctx, resolvedDefinition, snapshot, assistantMessage, tools, emit, hooks.ToolGate)
			}
			newMessages = append(newMessages, cloneMessages(toolBatch.messages)...)
			transcript = append(transcript, cloneMessages(toolBatch.messages)...)
			if isToolCallsSuspended(err) {
				setPendingToolControlState(snapshot, turn, assistantMessage)
				snapshot.Error = ""
				return snapshot, newMessages, err
			}
			if commitErr := recordJournal(context.WithoutCancel(ctx), transcript, false); commitErr != nil {
				err = errors.Join(err, commitErr)
				snapshot.Error = err.Error()
				return snapshot, newMessages, err
			}
			var loopGuardErr error
			if err == nil && !preSteeredUsed && assistantMessage.StopReason != StopReasonLength {
				if resolvedDefinition.LoopGuard.MaxRepeatedFailedCalls > 0 {
					loopGuardErr = trackRepeatedFailedToolCalls(failedToolCalls, assistantMessage.ToolCalls, toolBatch.messages, resolvedDefinition.LoopGuard.MaxRepeatedFailedCalls)
				}
				if loopGuardErr == nil && resolvedDefinition.LoopGuard.MaxRepeatedIdenticalCalls > 0 {
					loopGuardErr = identicalToolCalls.track(assistantMessage.ToolCalls, toolBatch.messages, resolvedDefinition.LoopGuard.MaxRepeatedIdenticalCalls)
				}
			}
			turnContext := AgentTurnContext{
				Message: cloneMessage(assistantMessage), ToolResults: cloneMessages(toolBatch.messages),
				Context: buildAgentContext(resolvedDefinition, *snapshot, tools), NewMessages: cloneMessages(newMessages),
				StepUsage: cloneModelStepUsage(stepUsage),
			}
			decision, finishErr := finishAgentTurn(ctx, resolvedDefinition, turnContext, emit, runtimeState)
			if err != nil || finishErr != nil || loopGuardErr != nil {
				err = errors.Join(err, finishErr, loopGuardErr)
				snapshot.Error = err.Error()
				return snapshot, newMessages, err
			}
			lastCompletedTurn = &turnContext
			prepareNextTurn = resolvedDefinition.PrepareNextTurn
			if decision.Action == TurnActionEnd {
				snapshot.Error = ""
				return snapshot, newMessages, nil
			}
			explicitContinuation = decision.Action == TurnActionContinue

			hasMoreToolCalls = len(assistantMessage.ToolCalls) > 0 && !toolBatch.terminate && !preSteeredUsed
			if !preSteeredUsed {
				pendingMessages, err = dequeueHookMessages(ctx, hooks.GetSteeringMessages)
				if err != nil {
					snapshot.Error = err.Error()
					return snapshot, newMessages, err
				}
			}
			if hasMoreToolCalls || len(pendingMessages) > 0 {
				explicitContinuation = false
			}
			turn++
		}

		followUpMessages, err := dequeueHookMessages(ctx, hooks.GetFollowUpMessages)
		if err != nil {
			snapshot.Error = err.Error()
			return snapshot, newMessages, err
		}
		if len(followUpMessages) > 0 {
			explicitContinuation = false
			pendingMessages = followUpMessages
			continue
		}
		if explicitContinuation {
			explicitContinuation = false
			continue
		}

		snapshot.Error = ""
		return snapshot, newMessages, nil
	}
}

// nilAssistantStream rejects malformed adapters before invoking any stream
// method, including typed nil implementations stored in a non-nil interface.
func nilAssistantStream(stream AssistantStream) bool {
	if stream == nil {
		return true
	}
	value := reflect.ValueOf(stream)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return value.IsNil()
	default:
		return false
	}
}

func (e *Engine) generateAssistant(ctx context.Context, definition AgentDefinition, snapshot *AgentSnapshot, tools []ToolDefinition, emit EventSink) (Message, []ToolDefinition, error) {
	msg, resolvedTools, _, err := e.generateAssistantStep(ctx, definition, snapshot, tools, 1, emit)
	return msg, resolvedTools, err
}

func (e *Engine) generateAssistantStep(ctx context.Context, definition AgentDefinition, snapshot *AgentSnapshot, tools []ToolDefinition, step int, emit EventSink) (Message, []ToolDefinition, *ModelStepUsage, error) {
	modelMessages := cloneMessages(snapshot.Messages)
	hasSystemTranscript := GetCurrentSystemMessage(modelMessages) != nil
	systemPrompt := snapshot.SystemPrompt
	if !hasSystemTranscript && systemPrompt == "" {
		systemPrompt = definition.SystemPrompt
	}
	// A preparation callback may replace the request's authoring prompt. Fold
	// that explicit replacement before transformation; afterward the transformed
	// transcript is authoritative, including removal of all system messages.
	if hasSystemTranscript && systemPrompt != GetCurrentSystemPrompt(modelMessages) {
		head := NewSystemMessage(SystemMessagePayload{Content: systemPrompt, ToolsAdded: GetCurrentTools(modelMessages)})
		messages := []Message{head}
		for _, message := range modelMessages {
			if message.Role != RoleSystem {
				messages = append(messages, message)
			}
		}
		modelMessages = messages
	}
	modelMessages, err := definition.TransformContext(ctx, modelMessages)
	if err != nil {
		return Message{}, nil, nil, err
	}
	modelMessages, err = definition.ConvertToLLM(ctx, modelMessages)
	if err != nil {
		return Message{}, nil, nil, err
	}

	model, modelRef, err := definition.ResolveModel(ctx, *snapshot)
	if err != nil {
		return Message{}, nil, nil, err
	}

	if hasSystemTranscript || GetCurrentSystemMessage(modelMessages) != nil {
		systemPrompt = GetCurrentSystemPrompt(modelMessages)
	}

	streamCtx, cancelStream := context.WithCancel(ctx)
	defer cancelStream()
	startedAt := time.Now()
	stream, err := model.Stream(streamCtx, ModelRequest{
		Model:                 modelRef,
		SystemPrompt:          systemPrompt,
		Messages:              modelMessages,
		Tools:                 tools,
		ThinkingLevel:         snapshot.ThinkingLevel,
		SessionID:             snapshot.SessionID,
		Transport:             definition.Transport,
		MaxRetryDelayMs:       definition.MaxRetryDelayMs,
		ThinkingBudgets:       cloneThinkingBudgets(definition.ThinkingBudgets),
		OnProviderStreamEvent: definition.OnProviderStreamEvent,
	})
	if err != nil {
		return Message{}, nil, nil, err
	}

	if nilAssistantStream(stream) {
		return Message{}, nil, nil, errors.New("agent: model adapter returned nil AssistantStream without error")
	}

	// On abnormal unwinding, release the request before closing its stream.
	// Close implementations must honor cancellation; uncooperative host streams
	// cannot be forcibly terminated. Normal Close -> Wait semantics stay below.
	streamClosed := false
	defer func() {
		if !streamClosed {
			cancelStream()
			_ = stream.Close()
		}
	}()
	started := false
	var lastPartial Message
	var eventErr error
	errorEventSeen := false
	events := stream.Events()
eventLoop:
	for {
		var event AssistantEvent
		var ok bool
		select {
		case <-ctx.Done():
			eventErr = errors.Join(eventErr, ctx.Err())
			break eventLoop
		case event, ok = <-events:
			if !ok {
				break eventLoop
			}
		}

		if event.Message.Role != "" && event.Message.Role != RoleAssistant {
			eventErr = errors.Join(eventErr, event.Err, fmt.Errorf("agent: model stream event has invalid role %q; expected assistant", event.Message.Role))
			break eventLoop
		}
		partial := cloneMessage(event.Message)
		partial.ThinkingLevel = snapshot.ThinkingLevel
		if partial.Role == "" {
			partial.Role = RoleAssistant
		}
		if partial.Timestamp.IsZero() {
			partial.Timestamp = time.Now().UTC()
		}
		lastPartial = cloneMessage(partial)

		if event.Type == AssistantEventStart {
			if !started {
				started = true
				emitEvent(emit, AgentEvent{Type: EventMessageStart, ModelResponse: true, Message: &partial})
			}
			continue
		}
		if event.Type == AssistantEventError {
			errorEventSeen = true
			// A stream may carry its original cause only on the terminal event,
			// while Wait returns the provider's error message with a nil Go error.
			eventErr = errors.Join(eventErr, event.Err)
			continue
		}
		if event.Type == AssistantEventDone {
			continue
		}
		if !started {
			started = true
			emitEvent(emit, AgentEvent{Type: EventMessageStart, ModelResponse: true, Message: &partial})
		}
		emitEvent(emit, AgentEvent{
			Type:          EventMessageUpdate,
			ModelResponse: true,
			Message:       &partial,
			Delta:         event.Delta,
			UpdateType:    event.Type,
			ContentIndex:  event.ContentIndex,
			Reason:        event.Reason,
			ToolCall:      cloneToolCallPtr(event.ToolCall),
			Err:           event.Err,
		})
	}

	streamClosed = true
	closeErr := stream.Close()
	finalMessage, waitErr := stream.Wait()
	streamErr := errors.Join(eventErr, waitErr, closeErr)
	// An error terminal event is failure evidence even without a Go cause.
	// Preserve consistent provider error/abort messages without inventing a
	// new cause, but never allow a contradictory successful Wait to revive it.
	if errorEventSeen && streamErr == nil && !isErrorAssistantMessage(finalMessage) {
		streamErr = errors.New("agent: model stream reported terminal error before successful final message")
	}
	if finalMessage.Role != "" && finalMessage.Role != RoleAssistant {
		streamErr = errors.Join(streamErr, fmt.Errorf("agent: model stream final message has invalid role %q; expected assistant", finalMessage.Role))
		// Reject the malformed envelope, rather than granting model output a
		// host/system/tool role or treating its tool calls as valid intent.
		finalMessage = Message{}
	}
	terminalErr := streamErr

	if streamErr != nil {
		if finalMessage.Role == "" && len(finalMessage.Parts) == 0 && len(finalMessage.ToolCalls) == 0 && started {
			finalMessage = cloneMessage(lastPartial)
		}
		// Preserve an independent provider terminal failure alongside transport causes.
		// Do not reinterpret a matching cancellation message as a new non-cancel error.
		if isErrorAssistantMessage(finalMessage) {
			providerError := finalMessage.ErrorMessage
			if providerError == "" && finalMessage.StopReason == StopReasonError {
				providerError = "assistant generation failed"
			}
			if providerError != "" && providerError != streamErr.Error() {
				terminalErr = errors.Join(errors.New(providerError), streamErr)
			}
		}
		if !isErrorAssistantMessage(finalMessage) {
			finalMessage.StopReason = StopReasonError
			if errors.Is(streamErr, context.Canceled) {
				finalMessage.StopReason = StopReasonAborted
			}
		}
		if finalMessage.ErrorMessage == "" || finalMessage.ErrorMessage == streamErr.Error() {
			finalMessage.ErrorMessage = streamErr.Error()
		} else {
			finalMessage.ErrorMessage += "\n" + streamErr.Error()
		}
	}
	finalMessage = cloneMessage(finalMessage)
	finalMessage.ThinkingLevel = snapshot.ThinkingLevel
	if finalMessage.Role == "" {
		finalMessage.Role = RoleAssistant
	}
	if finalMessage.Timestamp.IsZero() {
		finalMessage.Timestamp = time.Now().UTC()
	}
	stepUsage := buildModelStepUsage(ctx, step, modelRef, finalMessage, time.Since(startedAt))
	snapshot.Messages = append(snapshot.Messages, finalMessage)

	if !started {
		emitEvent(emit, AgentEvent{Type: EventMessageStart, ModelResponse: true, Message: &finalMessage})
	}
	emitEvent(emit, AgentEvent{Type: EventMessageEnd, ModelResponse: true, Message: &finalMessage, StepUsage: cloneModelStepUsage(stepUsage), Err: terminalErr})
	return finalMessage, tools, stepUsage, nil
}

func (e *Engine) executeToolCalls(ctx context.Context, definition AgentDefinition, snapshot *AgentSnapshot, assistant Message, tools []ToolDefinition, emit EventSink, gate ToolGateHook) (executedToolBatch, error) {
	if gate != nil {
		return e.executeToolCallsGated(ctx, definition, snapshot, assistant, tools, emit, gate)
	}
	return e.executeToolCallsOrdinary(ctx, definition, snapshot, assistant, tools, emit)
}

func (e *Engine) executeToolCallsOrdinary(ctx context.Context, definition AgentDefinition, snapshot *AgentSnapshot, assistant Message, tools []ToolDefinition, emit EventSink) (executedToolBatch, error) {
	if len(assistant.ToolCalls) == 0 {
		return executedToolBatch{}, nil
	}
	toolMap := make(map[string]ToolDefinition, len(tools))
	for _, tool := range tools {
		toolMap[tool.Name] = tool
	}
	currentContext := buildAgentContext(definition, *snapshot, tools)
	snapshot.PendingToolCalls = make([]PendingToolCall, 0, len(assistant.ToolCalls))
	defer func() {
		snapshot.PendingToolCalls = nil
	}()

	sequential := definition.ToolExecution == ToolExecutionSequential
	if !sequential {
		for _, call := range assistant.ToolCalls {
			if tool, ok := toolMap[call.Name]; ok && tool.ExecutionMode == ToolExecutionSequential {
				sequential = true
				break
			}
		}
	}

	var (
		outcomes []toolOutcome
		err      error
	)
	if sequential {
		outcomes, err = e.executeToolCallsSequential(ctx, definition, snapshot, assistant, currentContext, toolMap, emit)
	} else {
		outcomes, err = e.executeToolCallsParallel(ctx, definition, snapshot, assistant, currentContext, toolMap, emit)
	}
	if ctx.Err() != nil && len(outcomes) < len(assistant.ToolCalls) {
		for _, original := range assistant.ToolCalls[len(outcomes):] {
			call := cloneToolCall(original)
			outcomes = append(outcomes, rejectedToolOutcome(call, ctx.Err(), ToolFailureCanceled))
		}
	}

	toolMessages := make([]Message, 0, len(outcomes))
	for _, outcome := range outcomes {
		toolMessage := NewToolResultMessage(outcome.call, publicToolOutcome(outcome).Result, outcome.isError)
		snapshot.Messages = append(snapshot.Messages, toolMessage)
		toolMessages = append(toolMessages, toolMessage)
		msg := cloneMessage(toolMessage)
		emitEvent(emit, AgentEvent{Type: EventMessageStart, Message: &msg})
		emitEvent(emit, AgentEvent{Type: EventMessageEnd, Message: &msg})
	}
	batch := executedToolBatch{
		messages:  toolMessages,
		terminate: shouldTerminateToolBatch(outcomes),
	}
	if err != nil {
		return batch, err
	}
	return batch, ctx.Err()
}

func (e *Engine) executeToolCallsGated(ctx context.Context, definition AgentDefinition, snapshot *AgentSnapshot, assistant Message, tools []ToolDefinition, emit EventSink, gate ToolGateHook) (executedToolBatch, error) {
	if len(assistant.ToolCalls) == 0 {
		return executedToolBatch{}, nil
	}
	if err := validateNormalizedToolCallIDs(assistant.ToolCalls); err != nil {
		return executedToolBatch{}, err
	}
	if err := validatePendingToolArguments(assistant); err != nil {
		return executedToolBatch{}, err
	}
	toolMap := make(map[string]ToolDefinition, len(tools))
	for _, tool := range tools {
		toolMap[tool.Name] = tool
	}
	currentContext := buildAgentContext(definition, *snapshot, tools)
	snapshot.PendingToolCalls = pendingToolCallsForAssistant(assistant)
	clearPending := true
	defer func() {
		if clearPending {
			snapshot.PendingToolCalls = nil
		}
	}()

	prepared := make([]preparedToolCall, 0, len(assistant.ToolCalls))
	suspended := make([]SuspendedToolCall, 0)
	scope, _ := ctx.Value(journalKey{}).(*journalScope)
	journaled := scope != nil && scope.journal != nil
	var preflightErr error
	for _, original := range assistant.ToolCalls {
		item, suspension, err := e.prepareGatedToolCall(ctx, definition, assistant, currentContext, toolMap, original, gate)
		if err != nil {
			if !journaled {
				return executedToolBatch{}, err
			}
			if ctx.Err() == nil {
				// Preflight runs before any executor. A failed approval service
				// must stop the whole batch, including allowed/suspended siblings,
				// while settling their known not-dispatched results in the journal.
				preflightErr = err
				prepared = make([]preparedToolCall, 0, len(assistant.ToolCalls))
				for _, call := range assistant.ToolCalls {
					failure := &ToolExecutionError{Code: ToolFailureHook, Message: "Tool batch was not executed because approval preflight failed", Err: err}
					prepared = append(prepared, preparedFailure(call, nil, failure, ToolFailureHook))
				}
				suspended = nil
				break
			}
			// A canceled approval wait may report ctx.Err as its gate error.
			// No tool has entered during this batch's preflight; settle the
			// rejected call along with any previously suspended siblings.
			item = preparedFailure(original, nil, err, ToolFailureCanceled)
		}
		prepared = append(prepared, item)
		if suspension != nil {
			suspended = append(suspended, SuspendedToolCall{
				ToolCall:  cloneToolCall(suspension.ToolCall),
				Arguments: append(json.RawMessage(nil), suspension.Arguments...),
				Reason:    suspension.Reason,
			})
		}
	}
	if ctx.Err() != nil && !journaled {
		return executedToolBatch{}, ctx.Err()
	}
	// A journal must settle every canceled call before clearing durable intent.
	// Unjournaled preflight retains its existing no-result cancellation contract.
	if len(suspended) > 0 && ctx.Err() == nil {
		clearPending = false
		return executedToolBatch{}, &ToolCallsSuspendedError{Calls: suspended}
	}

	sequential := definition.ToolExecution == ToolExecutionSequential
	if !sequential {
		for _, item := range prepared {
			if item.tool.ExecutionMode == ToolExecutionSequential {
				sequential = true
				break
			}
		}
	}

	var (
		outcomes []toolOutcome
		err      error
	)
	if sequential {
		outcomes, err = e.executePreparedToolCallsSequential(ctx, definition, assistant, prepared, emit)
	} else {
		outcomes, err = e.executePreparedToolCallsParallel(ctx, definition, assistant, prepared, emit)
	}
	if ctx.Err() != nil && len(outcomes) < len(prepared) {
		for _, item := range prepared[len(outcomes):] {
			outcome := rejectedToolOutcome(item.call, ctx.Err(), ToolFailureCanceled)
			outcome.args = cloneAny(item.args)
			outcomes = append(outcomes, outcome)
		}
	}

	toolMessages := make([]Message, 0, len(outcomes))
	for _, outcome := range outcomes {
		toolMessage := NewToolResultMessage(outcome.call, publicToolOutcome(outcome).Result, outcome.isError)
		snapshot.Messages = append(snapshot.Messages, toolMessage)
		toolMessages = append(toolMessages, toolMessage)
		msg := cloneMessage(toolMessage)
		emitEvent(emit, AgentEvent{Type: EventMessageStart, Message: &msg})
		emitEvent(emit, AgentEvent{Type: EventMessageEnd, Message: &msg})
	}
	batch := executedToolBatch{
		messages:  toolMessages,
		terminate: shouldTerminateToolBatch(outcomes),
	}
	return batch, errors.Join(preflightErr, err, ctx.Err())
}

func pendingToolCallsForAssistant(assistant Message) []PendingToolCall {
	pending := make([]PendingToolCall, 0, len(assistant.ToolCalls))
	for _, call := range assistant.ToolCalls {
		pending = append(pending, PendingToolCall{
			ToolCallID:         call.ID,
			OriginalToolCallID: call.OriginalID,
			ToolName:           call.Name,
		})
	}
	return pending
}

func (e *Engine) prepareGatedToolCall(ctx context.Context, definition AgentDefinition, assistant Message, currentContext AgentContext, tools map[string]ToolDefinition, original ToolCall, gate ToolGateHook) (preparedToolCall, *SuspendedToolCall, error) {
	return e.prepareToolInvocation(ctx, definition, assistant, currentContext, tools, original, gate, nil)
}

func (e *Engine) executePreparedToolCallsSequential(ctx context.Context, definition AgentDefinition, assistant Message, prepared []preparedToolCall, emit EventSink) ([]toolOutcome, error) {
	outcomes := make([]toolOutcome, 0, len(prepared))
	for _, item := range prepared {
		if ctx.Err() != nil && !item.immediate {
			item = preparedFailure(item.call, item.args, ctx.Err(), ToolFailureCanceled)
		}
		emitToolExecutionStart(emit, item.call, item.args)
		outcome, err := e.executePreparedTool(ctx, definition, assistant, item, emit)
		if err != nil {
			return nil, err
		}
		outcomes = append(outcomes, outcome)
		if ctx.Err() != nil {
			break
		}
	}
	return outcomes, nil
}

func (e *Engine) executePreparedToolCallsParallel(ctx context.Context, definition AgentDefinition, assistant Message, prepared []preparedToolCall, emit EventSink) ([]toolOutcome, error) {
	if ctx.Err() != nil {
		for i := range prepared {
			if !prepared[i].immediate {
				prepared[i] = preparedFailure(prepared[i].call, prepared[i].args, ctx.Err(), ToolFailureCanceled)
			}
		}
	}

	outcomes := make([]toolOutcome, len(prepared))
	var (
		wg       sync.WaitGroup
		firstErr error
		errMu    sync.Mutex
	)
	for i, item := range prepared {
		emitToolExecutionStart(emit, item.call, item.args)
		if item.immediate {
			outcome, err := e.executePreparedTool(ctx, definition, assistant, item, emit)
			if err != nil {
				return nil, err
			}
			outcomes[i] = outcome
			continue
		}

		wg.Add(1)
		go func(index int, current preparedToolCall) {
			defer wg.Done()
			outcome, err := e.executePreparedTool(ctx, definition, assistant, current, emit)
			if err != nil {
				errMu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				errMu.Unlock()
				return
			}
			outcomes[index] = outcome
		}(i, item)
	}
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}
	return outcomes, nil
}

func (e *Engine) executeToolCallsSequential(ctx context.Context, definition AgentDefinition, snapshot *AgentSnapshot, assistant Message, currentContext AgentContext, tools map[string]ToolDefinition, emit EventSink) ([]toolOutcome, error) {
	outcomes := make([]toolOutcome, 0, len(assistant.ToolCalls))
	for _, call := range assistant.ToolCalls {
		prepared, aborted, err := e.prepareToolCall(ctx, definition, snapshot, assistant, currentContext, tools, call, emit)
		if err != nil {
			return nil, err
		}
		outcome, err := e.executePreparedTool(ctx, definition, assistant, prepared, emit)
		if err != nil {
			return nil, err
		}
		outcomes = append(outcomes, outcome)
		if aborted || ctx.Err() != nil {
			break
		}
	}
	return outcomes, nil
}

func (e *Engine) executeToolCallsParallel(ctx context.Context, definition AgentDefinition, snapshot *AgentSnapshot, assistant Message, currentContext AgentContext, tools map[string]ToolDefinition, emit EventSink) ([]toolOutcome, error) {
	prepared := make([]preparedToolCall, 0, len(assistant.ToolCalls))
	for _, call := range assistant.ToolCalls {
		item, aborted, err := e.prepareToolCall(ctx, definition, snapshot, assistant, currentContext, tools, call, emit)
		if err != nil {
			return nil, err
		}
		prepared = append(prepared, item)
		if aborted {
			break
		}
	}
	if ctx.Err() != nil {
		for i := range prepared {
			if prepared[i].immediate {
				continue
			}
			prepared[i] = preparedFailure(prepared[i].call, prepared[i].args, ctx.Err(), ToolFailureCanceled)
		}
	}

	outcomes := make([]toolOutcome, len(prepared))
	var (
		wg       sync.WaitGroup
		firstErr error
		errMu    sync.Mutex
	)
	for i, item := range prepared {
		if item.immediate {
			outcome, err := e.executePreparedTool(ctx, definition, assistant, item, emit)
			if err != nil {
				return nil, err
			}
			outcomes[i] = outcome
			continue
		}

		wg.Add(1)
		go func(index int, current preparedToolCall) {
			defer wg.Done()
			outcome, err := e.executePreparedTool(ctx, definition, assistant, current, emit)
			if err != nil {
				errMu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				errMu.Unlock()
				return
			}
			outcomes[index] = outcome
		}(i, item)
	}
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}
	return outcomes, nil
}

func (e *Engine) prepareToolCall(ctx context.Context, definition AgentDefinition, snapshot *AgentSnapshot, assistant Message, currentContext AgentContext, tools map[string]ToolDefinition, original ToolCall, emit EventSink) (preparedToolCall, bool, error) {
	snapshot.PendingToolCalls = append(snapshot.PendingToolCalls, PendingToolCall{ToolCallID: original.ID, OriginalToolCallID: original.OriginalID, ToolName: original.Name})
	prepared, _, err := e.prepareToolInvocation(ctx, definition, assistant, currentContext, tools, original, nil, emit)
	return prepared, ctx.Err() != nil, err
}

func emitToolExecutionStart(emit EventSink, call ToolCall, args any) {
	emitEvent(emit, AgentEvent{
		Type:               EventToolExecutionStart,
		ToolCall:           &call,
		ToolCallID:         call.ID,
		OriginalToolCallID: call.OriginalID,
		ToolName:           call.Name,
		Args:               cloneAny(args),
	})
}

type preparedToolCall struct {
	call         ToolCall
	tool         ToolDefinition
	args         any
	context      AgentContext
	outcome      toolOutcome
	immediate    bool
	gate         ToolGateHook
	child        bool
	parentID     string
	onEntered    func()
	resultLimit  int
	summaryLimit int
}

type toolOutcome struct {
	call      ToolCall
	args      any
	result    ToolResult
	isError   bool
	err       error
	failure   *ToolFailure
	execution ToolExecutionInfo
}

func emitEvent(emit EventSink, event AgentEvent) {
	if emit == nil {
		return
	}
	if event.Timestamp.IsZero() {
		event.Timestamp = time.Now().UTC()
	}
	emit(cloneAgentEvent(event))
}

func cloneAgentEvent(event AgentEvent) AgentEvent {
	cloned := event
	cloned.Message = cloneMessagePtr(event.Message)
	cloned.Messages = cloneMessages(event.Messages)
	cloned.ToolCall = cloneToolCallPtr(event.ToolCall)
	cloned.Args = cloneAny(event.Args)
	if event.ToolResult != nil {
		result := cloneToolResult(*event.ToolResult)
		cloned.ToolResult = &result
	}
	if event.PartialToolResult != nil {
		result := cloneToolResult(*event.PartialToolResult)
		cloned.PartialToolResult = &result
	}
	cloned.ToolMessages = cloneMessages(event.ToolMessages)
	cloned.StepUsage = cloneModelStepUsage(event.StepUsage)
	cloned.Execution = cloneToolExecutionInfo(event.Execution)
	cloned.Failure = cloneToolFailure(event.Failure)
	return cloned
}

func errorToolResult(message string) ToolResult {
	return ToolResult{
		IsError: true,
		Content: []Part{{Type: PartTypeText, Text: message}},
	}
}

func normalizeMessages(messages []Message) []Message {
	normalized := make([]Message, 0, len(messages))
	for _, message := range messages {
		msg := cloneMessage(message)
		if msg.Timestamp.IsZero() {
			msg.Timestamp = time.Now().UTC()
		}
		normalized = append(normalized, msg)
	}
	return normalized
}

func cloneSnapshotPtr(snapshot *AgentSnapshot) *AgentSnapshot {
	if snapshot == nil {
		return &AgentSnapshot{}
	}
	value := cloneSnapshotValue(*snapshot)
	return &value
}

func cloneSnapshotValue(snapshot AgentSnapshot) AgentSnapshot {
	return AgentSnapshot{
		SessionID:              snapshot.SessionID,
		SystemPrompt:           snapshot.SystemPrompt,
		Model:                  cloneModelRef(snapshot.Model),
		RequestedThinkingLevel: snapshot.RequestedThinkingLevel,
		ThinkingLevel:          snapshot.ThinkingLevel,
		Messages:               cloneMessages(snapshot.Messages),
		PendingToolCalls:       clonePendingToolCalls(snapshot.PendingToolCalls),
		PendingToolControl:     clonePendingToolControl(snapshot.PendingToolControl),
		Error:                  snapshot.Error,
		Metadata:               cloneStringAnyMap(snapshot.Metadata),
	}
}

func cloneMessages(messages []Message) []Message {
	cloned := make([]Message, 0, len(messages))
	for _, message := range messages {
		cloned = append(cloned, cloneMessage(message))
	}
	return cloned
}

func cloneMessage(message Message) Message {
	return Message{
		ID:            message.ID,
		Role:          message.Role,
		System:        cloneSystemPayload(message.System),
		Kind:          message.Kind,
		Parts:         cloneParts(message.Parts),
		ToolCalls:     cloneToolCalls(message.ToolCalls),
		ToolResult:    cloneToolResultPayload(message.ToolResult),
		Timestamp:     message.Timestamp,
		API:           message.API,
		Provider:      message.Provider,
		Model:         message.Model,
		ResponseID:    message.ResponseID,
		ThinkingLevel: message.ThinkingLevel,
		Usage:         cloneUsage(message.Usage),
		Metadata:      cloneStringAnyMap(message.Metadata),
		Payload:       cloneStringAnyMap(message.Payload),
		StopReason:    message.StopReason,
		ErrorMessage:  message.ErrorMessage,
	}
}

func cloneUsage(usage *Usage) *Usage {
	if usage == nil {
		return nil
	}
	copied := *usage
	return &copied
}

func cloneModelStepUsage(usage *ModelStepUsage) *ModelStepUsage {
	if usage == nil {
		return nil
	}
	copied := *usage
	return &copied
}

func buildModelStepUsage(ctx context.Context, step int, requestModel ModelRef, message Message, duration time.Duration) *ModelStepUsage {
	if duration < 0 {
		duration = 0
	}
	provider := message.Provider
	if provider == "" {
		provider = requestModel.Provider
	}
	model := message.Model
	if model == "" {
		model = requestModel.Model
	}
	out := &ModelStepUsage{
		RunID:      runnerRunIDFromContext(ctx),
		Step:       step,
		Provider:   provider,
		Model:      model,
		Duration:   duration,
		StopReason: message.StopReason,
	}
	if u := message.Usage; u != nil && u.InputTokens >= 0 && u.OutputTokens >= 0 && u.CacheReadTokens >= 0 && u.CacheWriteTokens >= 0 && u.TotalTokens >= 0 {
		out.UsageKnown = true
		out.InputTokens = u.InputTokens
		out.OutputTokens = u.OutputTokens
		out.CacheReadTokens = u.CacheReadTokens
		out.CacheWriteTokens = u.CacheWriteTokens
		out.TotalTokens = u.TotalTokens
	}
	return out
}

func cloneParts(parts []Part) []Part {
	cloned := make([]Part, len(parts))
	copy(cloned, parts)
	return cloned
}

func cloneToolCalls(calls []ToolCall) []ToolCall {
	cloned := make([]ToolCall, 0, len(calls))
	for _, call := range calls {
		cloned = append(cloned, cloneToolCall(call))
	}
	return cloned
}

// Tool arguments distinguish an absent object from an explicitly empty edit.
func cloneToolArgumentMap(arguments map[string]any) map[string]any {
	if arguments != nil && len(arguments) == 0 {
		return map[string]any{}
	}
	return cloneStringAnyMap(arguments)
}

func cloneToolCall(call ToolCall) ToolCall {
	var arguments []byte
	if len(call.Arguments) > 0 {
		arguments = append(arguments, call.Arguments...)
	}
	return ToolCall{
		ID:               call.ID,
		OriginalID:       call.OriginalID,
		Name:             call.Name,
		Namespace:        call.Namespace,
		Arguments:        arguments,
		ParsedArgs:       cloneToolArgumentMap(call.ParsedArgs),
		ThoughtSignature: call.ThoughtSignature,
	}
}

func cloneToolCallPtr(call *ToolCall) *ToolCall {
	if call == nil {
		return nil
	}
	cloned := cloneToolCall(*call)
	return &cloned
}

func cloneToolResult(result ToolResult) ToolResult {
	return ToolResult{
		Content:           cloneParts(result.Content),
		Details:           cloneAny(result.Details),
		StructuredContent: append(json.RawMessage(nil), result.StructuredContent...),
		IsError:           result.IsError, Terminate: result.Terminate,
		Execution: cloneToolExecutionInfo(result.Execution), Failure: cloneToolFailure(result.Failure),
		ChildCalls: cloneChildCallReport(result.ChildCalls),
	}
}

func mergeToolResult(base ToolResult, override ToolResult) ToolResult {
	merged := cloneToolResult(base)
	if override.Content != nil {
		merged.Content = cloneParts(override.Content)
		merged.StructuredContent = nil
	}
	if override.StructuredContent != nil {
		merged.StructuredContent = append(json.RawMessage(nil), override.StructuredContent...)
	}
	if override.IsError {
		merged.IsError = true
	}
	if override.Details != nil {
		merged.Details = cloneAny(override.Details)
	}
	if override.Terminate {
		merged.Terminate = true
	}
	return merged
}

type executedToolBatch struct {
	messages  []Message
	terminate bool
}

func shouldTerminateToolBatch(outcomes []toolOutcome) bool {
	if len(outcomes) == 0 {
		return false
	}
	for _, outcome := range outcomes {
		if !outcome.result.Terminate {
			return false
		}
	}
	return true
}

func (e *Engine) failTruncatedToolCalls(snapshot *AgentSnapshot, calls []ToolCall, emit EventSink) executedToolBatch {
	messages := make([]Message, 0, len(calls))
	for _, original := range calls {
		call := cloneToolCall(original)
		emitToolExecutionStart(emit, call, nil)
		result := errorToolResult("tool call was not executed because the model response was truncated")
		emitEvent(emit, AgentEvent{
			Type:               EventToolExecutionEnd,
			ToolCall:           &call,
			ToolCallID:         call.ID,
			OriginalToolCallID: call.OriginalID,
			ToolName:           call.Name,
			ToolResult:         &result,
			IsError:            true,
		})
		message := NewToolResultMessage(call, result, true)
		snapshot.Messages = append(snapshot.Messages, message)
		messages = append(messages, message)
		msg := cloneMessage(message)
		emitEvent(emit, AgentEvent{Type: EventMessageStart, Message: &msg})
		emitEvent(emit, AgentEvent{Type: EventMessageEnd, Message: &msg})
	}
	return executedToolBatch{messages: messages}
}

func (e *Engine) failUnexecutedToolCalls(snapshot *AgentSnapshot, calls []ToolCall, reason string, emit EventSink) executedToolBatch {
	messages := make([]Message, 0, len(calls))
	for _, original := range calls {
		call := cloneToolCall(original)
		result := errorToolResult(reason)
		message := NewToolResultMessage(call, result, true)
		message.ToolResult.Provenance = ToolResultProvenanceGenerationFailedUnexecuted
		snapshot.Messages = append(snapshot.Messages, message)
		messages = append(messages, message)
		msg := cloneMessage(message)
		emitEvent(emit, AgentEvent{Type: EventMessageStart, Message: &msg})
		emitEvent(emit, AgentEvent{Type: EventMessageEnd, Message: &msg})
	}
	return executedToolBatch{messages: messages}
}

func (e *Engine) skipToolCallsForSteering(snapshot *AgentSnapshot, calls []ToolCall, emit EventSink) executedToolBatch {
	const reason = "tool execution skipped because a newer user instruction arrived"
	messages := make([]Message, 0, len(calls))
	for _, original := range calls {
		call := cloneToolCall(original)
		emitToolExecutionStart(emit, call, nil)
		execInfo := ToolExecutionInfo{Local: ToolLocalNotStarted, Remote: ToolRemoteNotDispatched}
		failure := &ToolFailure{Code: ToolFailureCanceled}
		result := errorToolResult(reason)
		result.Execution = &execInfo
		result.Failure = failure
		emitEvent(emit, AgentEvent{
			Type:               EventToolExecutionEnd,
			ToolCall:           &call,
			ToolCallID:         call.ID,
			OriginalToolCallID: call.OriginalID,
			ToolName:           call.Name,
			Execution:          &execInfo,
			Failure:            failure,
			Provenance:         ToolResultProvenanceSkippedBySteering,
			ToolResult:         &result,
			IsError:            true,
		})
		message := NewToolResultMessage(call, result, true)
		message.ToolResult.Provenance = ToolResultProvenanceSkippedBySteering
		snapshot.Messages = append(snapshot.Messages, message)
		messages = append(messages, message)
		msg := cloneMessage(message)
		emitEvent(emit, AgentEvent{Type: EventMessageStart, Message: &msg})
		emitEvent(emit, AgentEvent{Type: EventMessageEnd, Message: &msg})
	}
	return executedToolBatch{messages: messages}
}

func checkRunLimits(limits RunLimits, startedAt time.Time, totalTokens, inputTokens int64) error {
	if limits.MaxDuration > 0 && time.Since(startedAt) >= limits.MaxDuration {
		return fmt.Errorf("%w: duration exceeded %v", ErrRunBudgetExceeded, limits.MaxDuration)
	}
	if limits.MaxTotalTokens > 0 && totalTokens >= limits.MaxTotalTokens {
		return fmt.Errorf("%w: total tokens %d reached limit %d", ErrRunBudgetExceeded, totalTokens, limits.MaxTotalTokens)
	}
	if limits.MaxInputTokens > 0 && inputTokens >= limits.MaxInputTokens {
		return fmt.Errorf("%w: input tokens %d reached limit %d", ErrRunBudgetExceeded, inputTokens, limits.MaxInputTokens)
	}
	return nil
}

func saturatingAddInt64(a, b int64) int64 {
	if b <= 0 {
		return a
	}
	const maxInt64 = int64(^uint64(0) >> 1)
	if a > maxInt64-b {
		return maxInt64
	}
	return a + b
}

func trackRepeatedFailedToolCalls(counts map[string]int, calls []ToolCall, toolMessages []Message, limit int) error {
	if limit <= 0 {
		return nil
	}
	for i, call := range calls {
		if i >= len(toolMessages) {
			break
		}
		payload := toolMessages[i].ToolResult
		if payload == nil || !payload.IsError || payload.Provenance != "" {
			continue
		}
		key := canonicalFailedToolCallKey(call)
		counts[key]++
		if counts[key] >= limit {
			return fmt.Errorf("%w: tool %q failed %d times with identical arguments", ErrRepeatedToolCallLoop, call.Name, counts[key])
		}
	}
	return nil
}

func canonicalFailedToolCallKey(call ToolCall) string {
	raw := bytes.TrimSpace(call.Arguments)
	if len(raw) == 0 && len(call.ParsedArgs) > 0 {
		if encoded, err := json.Marshal(call.ParsedArgs); err == nil {
			raw = encoded
		}
	} else if len(raw) > 0 {
		var parsed any
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		if dec.Decode(&parsed) == nil {
			if canonical, err := json.Marshal(parsed); err == nil {
				raw = canonical
			}
		}
	}
	return call.Name + "\x00" + string(raw)
}

type identicalToolCallTracker struct {
	last string
	run  int
}

func (t *identicalToolCallTracker) reset() {
	t.last = ""
	t.run = 0
}

func (t *identicalToolCallTracker) track(calls []ToolCall, toolMessages []Message, limit int) error {
	if limit <= 0 {
		return nil
	}
	for i, call := range calls {
		if i >= len(toolMessages) {
			break
		}
		payload := toolMessages[i].ToolResult
		if payload == nil || payload.Provenance != "" {
			continue
		}
		key := canonicalIdenticalToolCallKey(call, payload)
		if key == t.last {
			t.run++
		} else {
			t.last = key
			t.run = 1
		}
		if t.run >= limit {
			return fmt.Errorf("%w: tool %q repeated %d consecutive times with identical result", ErrRepeatedToolCallLoop, call.Name, t.run)
		}
	}
	return nil
}

func canonicalIdenticalToolCallKey(call ToolCall, payload *ToolResultPayload) string {
	state := "ok"
	if payload.IsError {
		state = "err"
	}
	return canonicalFailedToolCallKey(call) + "\x00" + state + "\x00" + canonicalToolResultFingerprint(payload)
}

func canonicalToolResultFingerprint(payload *ToolResultPayload) string {
	h := sha256.New()
	for i, part := range payload.Content {
		if i > 0 {
			_, _ = h.Write([]byte{'\x1f'})
		}
		_, _ = h.Write([]byte(part.Type))
		_, _ = h.Write([]byte{':'})
		switch part.Type {
		case PartTypeText:
			_, _ = h.Write([]byte(normalizeVolatileJSONText(part.Text)))
		default:
			_, _ = h.Write([]byte(part.MIMEType))
			_, _ = h.Write([]byte{':'})
			sum := sha256.Sum256([]byte(part.Data))
			_, _ = h.Write(sum[:8])
		}
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

func normalizeVolatileJSONText(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || (trimmed[0] != '{' && trimmed[0] != '[') {
		return trimmed
	}
	dec := json.NewDecoder(strings.NewReader(trimmed))
	dec.UseNumber()
	var parsed any
	if err := dec.Decode(&parsed); err != nil {
		return trimmed
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return trimmed
	}
	cleaned := stripVolatileResultFields(parsed)
	encoded, err := json.Marshal(cleaned)
	if err != nil {
		return trimmed
	}
	return string(encoded)
}

func stripVolatileResultFields(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			if isVolatileToolResultKey(k) {
				continue
			}
			out[k] = stripVolatileResultFields(val)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = stripVolatileResultFields(item)
		}
		return out
	default:
		return v
	}
}

func isVolatileToolResultKey(key string) bool {
	switch key {
	case "durationMs", "duration_ms", "elapsedMs", "elapsed_ms", "latencyMs", "latency_ms",
		"finishedAt", "finished_at", "startedAt", "started_at",
		"capturedAt", "captured_at", "captured_as_of",
		"expiresAt", "expires_at", "next_page_expires_at",
		"timestamp", "request_id", "requestId", "trace_id", "traceId":
		return true
	}
	return false
}

type turnOverrides struct {
	context       *AgentContext
	systemPrompt  *string
	model         StreamModel
	modelRef      *ModelRef
	thinkingLevel *ThinkingLevel
}

func (o *turnOverrides) merge(update *AgentLoopTurnUpdate, snapshot *AgentSnapshot) {
	if update.Context != nil {
		context := cloneAgentContext(*update.Context)
		o.context = &context
		o.systemPrompt = nil
		snapshot.SystemPrompt = context.SystemPrompt
		snapshot.Messages = cloneMessages(context.Messages)
	}
	if update.SystemPrompt != nil {
		prompt := *update.SystemPrompt
		o.systemPrompt = &prompt
		snapshot.SystemPrompt = prompt
	}
	if update.Messages != nil {
		snapshot.Messages = cloneMessages(*update.Messages)
	}
	if update.Model != nil {
		o.model = update.Model
	}
	if update.ModelRef != nil {
		modelRef := cloneModelRef(*update.ModelRef)
		o.modelRef = &modelRef
		snapshot.Model = cloneModelRef(modelRef)
	}
	if update.ThinkingLevel != nil {
		thinkingLevel := *update.ThinkingLevel
		o.thinkingLevel = &thinkingLevel
	}
}

func (o turnOverrides) apply(definition AgentDefinition, snapshot *AgentSnapshot) AgentDefinition {
	if o.context != nil {
		definition.SystemPrompt = o.context.SystemPrompt
		definition.Tools = cloneTools(o.context.Tools)
		definition.ToolResolver = nil
		snapshot.SystemPrompt = o.context.SystemPrompt
	}
	if o.systemPrompt != nil {
		definition.SystemPrompt = *o.systemPrompt
		snapshot.SystemPrompt = *o.systemPrompt
	}
	if o.model != nil {
		definition.Model = o.model
		definition.ModelResolver = nil
	}
	if o.modelRef != nil {
		snapshot.Model = cloneModelRef(*o.modelRef)
		definition.DefaultModel = cloneModelRef(*o.modelRef)
	}
	if o.thinkingLevel != nil {
		definition.ThinkingLevel = *o.thinkingLevel
	}
	return definition
}

func cloneToolResultPayload(payload *ToolResultPayload) *ToolResultPayload {
	if payload == nil {
		return nil
	}
	cloned := *payload
	cloned.Content = cloneParts(payload.Content)
	cloned.Details = cloneAny(payload.Details)
	cloned.StructuredContent = append(json.RawMessage(nil), payload.StructuredContent...)
	cloned.Execution = cloneToolExecutionInfo(payload.Execution)
	cloned.Failure = cloneToolFailure(payload.Failure)
	cloned.ChildCalls = cloneChildCallReport(payload.ChildCalls)
	return &cloned
}

func clonePendingToolCalls(calls []PendingToolCall) []PendingToolCall {
	cloned := make([]PendingToolCall, len(calls))
	copy(cloned, calls)
	return cloned
}

func clonePendingToolControl(control *PendingToolControl) *PendingToolControl {
	if control == nil {
		return nil
	}
	cloned := *control
	return &cloned
}

func cloneStringAnyMap(input map[string]any) map[string]any {
	if len(input) == 0 {
		return nil
	}
	cloned := make(map[string]any, len(input))
	for key, value := range input {
		cloned[key] = cloneAny(value)
	}
	return cloned
}

func cloneTools(tools []ToolDefinition) []ToolDefinition {
	cloned := make([]ToolDefinition, len(tools))
	for i, tool := range tools {
		cloned[i] = tool
		cloned[i].Parameters = cloneStringAnyMap(tool.Parameters)
		cloned[i].OutputSchema = cloneStringAnyMap(tool.OutputSchema)
		cloned[i].ConstrainedSampling = tool.ConstrainedSampling.Clone()
		if tool.ChildTools != nil {
			cloned[i].ChildTools = append([]ToolDefinition{}, tool.ChildTools...)
			for j, child := range tool.ChildTools {
				cloned[i].ChildTools[j].Parameters = cloneStringAnyMap(child.Parameters)
				cloned[i].ChildTools[j].OutputSchema = cloneStringAnyMap(child.OutputSchema)
				cloned[i].ChildTools[j].ConstrainedSampling = child.ConstrainedSampling.Clone()
			}
		}
	}
	return cloned
}

func cloneModelRef(ref ModelRef) ModelRef {
	return ModelRef{
		Provider:       ref.Provider,
		Model:          ref.Model,
		ProviderConfig: cloneProviderConfig(ref.ProviderConfig),
		Metadata:       cloneStringAnyMap(ref.Metadata),
	}
}

func cloneProviderConfig(config ProviderConfig) ProviderConfig {
	return ProviderConfig{
		BaseURL: config.BaseURL,
		APIKey:  config.APIKey,
		Headers: cloneStringMap(config.Headers),
		Auth:    cloneProviderAuthConfig(config.Auth),
	}
}

func cloneProviderAuthConfig(config *ProviderAuthConfig) *ProviderAuthConfig {
	if config == nil {
		return nil
	}

	cloned := *config
	cloned.OAuth = cloneOAuthCredentials(config.OAuth)
	return &cloned
}

func cloneOAuthCredentials(credentials *OAuthCredentials) *OAuthCredentials {
	if credentials == nil {
		return nil
	}

	cloned := *credentials
	return &cloned
}

func cloneStringMap(input map[string]string) map[string]string {
	if len(input) == 0 {
		return nil
	}

	cloned := make(map[string]string, len(input))
	for key, value := range input {
		cloned[key] = value
	}
	return cloned
}

func cloneThinkingBudgets(budgets ThinkingBudgets) ThinkingBudgets {
	if len(budgets) == 0 {
		return nil
	}
	cloned := make(ThinkingBudgets, len(budgets))
	for level, budget := range budgets {
		cloned[level] = budget
	}
	return cloned
}

func resolveLoopDefinition(ctx context.Context, hooks LoopHooks, definition AgentDefinition, snapshot AgentSnapshot) (AgentDefinition, error) {
	if hooks.ResolveDefinition == nil {
		return definition, nil
	}

	resolved, err := hooks.ResolveDefinition(ctx, definition, cloneSnapshotValue(snapshot))
	if err != nil {
		return AgentDefinition{}, err
	}
	return resolved.Validate()
}

func dequeueHookMessages(ctx context.Context, getter func(context.Context) ([]Message, error)) ([]Message, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if getter == nil {
		return nil, nil
	}

	messages, err := getter(ctx)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return normalizeMessages(messages), nil
}

func appendMessagesWithEvents(snapshot *AgentSnapshot, messages []Message, emit EventSink) []Message {
	if len(messages) == 0 {
		return nil
	}

	normalized := normalizeMessages(messages)
	snapshot.Messages = append(snapshot.Messages, normalized...)
	for i := range normalized {
		msg := cloneMessage(normalized[i])
		emitEvent(emit, AgentEvent{Type: EventMessageStart, Message: &msg})
		emitEvent(emit, AgentEvent{Type: EventMessageEnd, Message: &msg})
	}
	return normalized
}

func buildAgentContext(definition AgentDefinition, snapshot AgentSnapshot, tools []ToolDefinition) AgentContext {
	return AgentContext{
		SystemPrompt: effectiveSystemPrompt(snapshot, definition),
		Messages:     cloneMessages(snapshot.Messages),
		Tools:        cloneTools(tools),
	}
}

func cloneAgentContext(context AgentContext) AgentContext {
	return AgentContext{
		SystemPrompt: context.SystemPrompt,
		Messages:     cloneMessages(context.Messages),
		Tools:        cloneTools(context.Tools),
	}
}

func parseToolArguments(tool ToolDefinition, call ToolCall) (any, error) {
	if tool.ParseArguments != nil {
		return tool.ParseArguments(cloneToolCall(call))
	}
	if call.ParsedArgs != nil {
		if err := checkArgumentStrings(call.ParsedArgs); err != nil {
			return nil, err
		}
		return cloneToolArgumentMap(call.ParsedArgs), nil
	}
	if len(call.Arguments) == 0 {
		return map[string]any{}, nil
	}
	if err := checkRawArgumentUnicode(call.Arguments); err != nil {
		return nil, err
	}

	decoder := json.NewDecoder(bytes.NewReader(call.Arguments))
	decoder.UseNumber()
	var parsed any
	if err := decoder.Decode(&parsed); err != nil {
		return nil, err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		if err == nil {
			return nil, fmt.Errorf("multiple JSON argument values")
		}
		return nil, err
	}
	// The decoder owns this value; validation checks the child byte budget
	// before making the first copy of the decoded representation.
	return parsed, nil
}

func isErrorAssistantMessage(message Message) bool {
	return message.StopReason == StopReasonError || message.StopReason == StopReasonAborted || message.ErrorMessage != ""
}

func cloneAny(value any) any {
	cloned := cloneReflectValue(reflect.ValueOf(value), make(map[cloneVisit]reflect.Value))
	if !cloned.IsValid() {
		return nil
	}
	return cloned.Interface()
}

type cloneVisit struct {
	typeOf   reflect.Type
	pointer  uintptr
	length   int
	capacity int
}

func cloneReflectValue(value reflect.Value, visited map[cloneVisit]reflect.Value) reflect.Value {
	if !value.IsValid() {
		return reflect.Value{}
	}
	// Error identities and their chains are immutable execution facts. Reflect
	// copying private error structs breaks errors.Is for sentinel causes retained
	// in Go-only outcome/report fields.
	if value.Type().Implements(reflect.TypeFor[error]()) {
		return value
	}

	switch value.Kind() {
	case reflect.Interface:
		if value.IsNil() {
			return reflect.Zero(value.Type())
		}
		cloned := cloneReflectValue(value.Elem(), visited)
		result := reflect.New(value.Type()).Elem()
		result.Set(cloned)
		return result
	case reflect.Pointer:
		if value.IsNil() {
			return reflect.Zero(value.Type())
		}
		visit := cloneVisit{typeOf: value.Type(), pointer: value.Pointer()}
		if cloned, ok := visited[visit]; ok {
			return cloned
		}
		result := reflect.New(value.Type().Elem())
		visited[visit] = result
		result.Elem().Set(cloneReflectValue(value.Elem(), visited))
		return result
	case reflect.Map:
		if value.IsNil() {
			return reflect.Zero(value.Type())
		}
		visit := cloneVisit{typeOf: value.Type(), pointer: value.Pointer()}
		if cloned, ok := visited[visit]; ok {
			return cloned
		}
		result := reflect.MakeMapWithSize(value.Type(), value.Len())
		visited[visit] = result
		iterator := value.MapRange()
		for iterator.Next() {
			result.SetMapIndex(iterator.Key(), cloneReflectValue(iterator.Value(), visited))
		}
		return result
	case reflect.Slice:
		if value.IsNil() {
			return reflect.Zero(value.Type())
		}
		visit := cloneVisit{typeOf: value.Type(), pointer: value.Pointer(), length: value.Len(), capacity: value.Cap()}
		if cloned, ok := visited[visit]; ok {
			return cloned
		}
		result := reflect.MakeSlice(value.Type(), value.Len(), value.Cap())
		visited[visit] = result
		for i := 0; i < value.Len(); i++ {
			result.Index(i).Set(cloneReflectValue(value.Index(i), visited))
		}
		return result
	case reflect.Array:
		result := reflect.New(value.Type()).Elem()
		for i := 0; i < value.Len(); i++ {
			result.Index(i).Set(cloneReflectValue(value.Index(i), visited))
		}
		return result
	case reflect.Struct:
		result := reflect.New(value.Type()).Elem()
		result.Set(value)
		for i := 0; i < value.NumField(); i++ {
			if result.Field(i).CanSet() && value.Type().Field(i).IsExported() {
				result.Field(i).Set(cloneReflectValue(value.Field(i), visited))
			}
		}
		return result
	default:
		return value
	}
}
