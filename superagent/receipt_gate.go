package superagent

import (
	"context"
	"errors"

	"github.com/Icatme/pi-go/agent"
)

// ReceiptGate lets a host render a verified tool receipt without spending
// another model turn. Use one gate per run. Configure it before use and call
// Check and TakeSteering serially. Discovery optionally names a read-only
// directory tool that can precede the goal. A batch, a different operation
// or any steering input permanently disables the shortcut.
type ReceiptGate[T any] struct {
	Goal      string
	Discovery string
	Poll      func(context.Context, int) ([]T, error)
	PollLimit int

	blocked bool
	pending []T
}

// TakeSteering replaces the worker's ordinary poll. A batch consumed by
// Check belongs to the worker and is returned here exactly once.
func (g *ReceiptGate[T]) TakeSteering(ctx context.Context, limit int) ([]T, error) {
	if limit <= 0 || g.Poll == nil {
		return nil, nil
	}
	if len(g.pending) > 0 {
		n := min(limit, len(g.pending))
		items := g.pending[:n:n]
		g.pending = g.pending[n:]
		return items, nil
	}
	items, err := g.poll(ctx, limit)
	if err != nil || len(items) != 0 {
		g.blocked = true
	}
	if err != nil {
		return nil, err
	}
	return items, nil
}

// Check also polls from the finish hook, outside the worker's recovery boundary.
func (g *ReceiptGate[T]) poll(ctx context.Context, limit int) (items []T, err error) {
	defer catchControlPanic("steering", &err)
	return g.Poll(ctx, limit)
}

// Check runs after ordinary turn hooks and before the worker's next poll.
// Accept must check the host's own receipt or classify a terminal failure.
// A successful tool result alone never ends a turn. When Check returns true,
// end the turn and use the host's verified response. Otherwise normal
// scheduling continues. Propagate poll errors instead of assuming no input.
func (g *ReceiptGate[T]) Check(ctx context.Context, turn agent.AgentTurnContext, accept func(*agent.ToolResultPayload) bool) (bool, error) {
	m := turn.Message
	if g.blocked || g.Goal == "" {
		return false, nil
	}
	// The runtime can execute calls even with a non-tool stop reason.
	// Unclassified operations invalidate the single-goal shortcut.
	if accept == nil || m.Role != agent.RoleAssistant || m.StopReason != agent.StopReasonToolUse || m.ErrorMessage != "" {
		g.blocked = len(m.ToolCalls) != 0 || len(turn.ToolResults) != 0
		return false, nil
	}
	if len(m.ToolCalls) != 1 || len(turn.ToolResults) != 1 {
		g.blocked = true
		return false, nil
	}
	call, result := m.ToolCalls[0], turn.ToolResults[0].ToolResult
	if call.ID == "" || call.Name == "" || result == nil || result.ToolCallID != call.ID || result.ToolName != call.Name ||
		result.Provenance == agent.ToolResultProvenanceGenerationFailedUnexecuted {
		g.blocked = true
		return false, nil
	}
	if call.Name != g.Goal {
		g.blocked = call.Name != g.Discovery
		return false, nil
	}
	if !result.IsError && (result.Failure != nil || result.Execution == nil || result.Execution.Local != agent.ToolLocalReturned) {
		return false, nil
	}
	if !accept(result) {
		return false, nil
	}
	if g.Poll != nil {
		if g.PollLimit <= 0 {
			return false, errors.New("superagent: receipt gate requires a positive steering limit")
		}
		items, err := g.TakeSteering(ctx, g.PollLimit)
		if err != nil {
			return false, err
		}
		if len(items) != 0 {
			g.pending = items
			return false, nil
		}
	}
	g.blocked = true
	return true, nil
}
