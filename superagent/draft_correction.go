package superagent

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"time"

	"github.com/Icatme/pi-go/agent"
)

// DraftCorrection is a trusted host instruction to revise an unsent draft.
// Tool may name one read or terminal handoff. Empty means text only. Never
// promote model output or tool results into Instruction.
type DraftCorrection struct {
	Instruction string
	Tool        string
}

type correctionToolKey struct{}

// ErrDraftCorrectionBudget means the requested revision would exceed the
// turn limit or consume time reserved for the final response.
var ErrDraftCorrectionBudget = errors.New("superagent: draft correction budget exhausted")

// CorrectionTool returns a selection hint for a dynamic tool resolver.
// The resolver must still verify current permissions before returning it.
func CorrectionTool(ctx context.Context) string {
	name, _ := ctx.Value(correctionToolKey{}).(string)
	return name
}

// WithDraftCorrection wraps one foreground invocation. Build a fresh
// definition for each run. After the existing finish hook, review receives
// the number of remaining turns available for correction (zero after the
// first correction or inside the deadline reserve). Return an empty
// correction to accept ordinary scheduling, or an error to reject the draft.
//
// The original tool resolver runs again on correction. Only the selected
// definition may execute, at most once. Hosts must not override these tools
// in a request or next-turn hook or select a mutation for re-execution.
func WithDraftCorrection(def agent.AgentDefinition, reserve time.Duration, review func(context.Context, agent.AgentTurnContext, int) (DraftCorrection, error)) agent.AgentDefinition {
	if review == nil {
		return def
	}
	base := def
	remaining := def.MaxTurns
	var validationErr error
	if remaining == 0 {
		var defaults agent.AgentDefinition
		defaults, validationErr = def.Validate()
		remaining = defaults.MaxTurns
	}
	inReserve := func(ctx context.Context) bool {
		deadline, limited := ctx.Deadline()
		return limited && time.Until(deadline) <= reserve
	}
	var revision DraftCorrection
	def.FinishTurn = func(ctx context.Context, turn agent.AgentTurnContext) (agent.AgentTurnDecision, error) {
		if validationErr != nil {
			return agent.AgentTurnDecision{}, validationErr
		}
		remaining--
		if base.FinishTurn != nil {
			decision, err := base.FinishTurn(ctx, turn)
			if err != nil || decision.Action != "" {
				return decision, err
			}
		}
		budget := max(remaining, 0)
		if revision.Instruction != "" || inReserve(ctx) {
			budget = 0
		}
		request, err := review(ctx, turn, budget)
		if err != nil || request.Instruction == "" {
			return agent.AgentTurnDecision{}, err
		}
		// A review can itself perform model calls or storage operations.
		if err := context.Cause(ctx); err != nil {
			return agent.AgentTurnDecision{}, err
		}
		if budget == 0 || inReserve(ctx) {
			return agent.AgentTurnDecision{}, ErrDraftCorrectionBudget
		}
		revision = request
		return agent.AgentTurnDecision{Action: agent.TurnActionContinue}, nil
	}
	var issued atomic.Bool
	var resolvedCorrection bool
	def.ToolResolver = func(ctx context.Context, snapshot agent.AgentSnapshot) ([]agent.ToolDefinition, error) {
		if revision.Instruction == "" {
			return base.ResolveTools(ctx, snapshot)
		}
		if revision.Tool == "" || issued.Load() {
			return nil, nil
		}
		tools, err := base.ResolveTools(context.WithValue(ctx, correctionToolKey{}, revision.Tool), snapshot)
		if err != nil {
			return nil, err
		}
		for _, tool := range tools {
			if tool.Name != revision.Tool || tool.Execute == nil {
				continue
			}
			execute := tool.Execute
			tool.Execute = func(ctx context.Context, call agent.ToolExecutionContext) (agent.ToolResult, error) {
				if !issued.CompareAndSwap(false, true) {
					return agent.ToolResult{}, errors.New("superagent: correction tool already used")
				}
				return execute(ctx, call)
			}
			resolvedCorrection = true
			return []agent.ToolDefinition{tool}, nil
		}
		return nil, nil
	}
	// A context override persists across turns and disables ToolResolver.
	// Allow a hook to remove tools but never carry unguarded executors into
	// the correction, even if their names match the selected tool.
	if base.PrepareRequest != nil || base.PrepareNextTurn != nil {
		def.PrepareRequest = func(ctx context.Context, in agent.PrepareRequestContext) (*agent.AgentLoopTurnUpdate, error) {
			var update *agent.AgentLoopTurnUpdate
			var err error
			if base.PrepareRequest != nil {
				update, err = base.PrepareRequest(ctx, in)
			}
			unrestricted := !resolvedCorrection && len(in.Context.Tools) != 0
			resolvedCorrection = false
			if update != nil && update.Context != nil {
				unrestricted = len(update.Context.Tools) != 0
			}
			if err == nil && revision.Instruction != "" && unrestricted {
				return nil, errors.New("superagent: tool override during draft correction")
			}
			return update, err
		}
	}
	// Inject only into the converted model input. The provider reads the
	// system transcript and the engine derives SystemPrompt from it for
	// custom models. Neither the journal nor backend selection changes.
	convert := base.ConvertToLLM
	if convert == nil {
		convert = agent.DefaultConvertToLLM
	}
	def.ConvertToLLM = func(ctx context.Context, messages []agent.Message) ([]agent.Message, error) {
		input, err := convert(ctx, messages)
		if err != nil || revision.Instruction == "" {
			return input, err
		}
		instruction := "The previous draft was not sent. Keep the original request and correct it. " + revision.Instruction
		return append(slices.Clip(input), agent.NewSystemMessage(agent.SystemMessagePayload{Content: instruction})), nil
	}
	return def
}
