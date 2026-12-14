package superagent

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Icatme/pi-go/agent"
)

func TestDraftCorrectionRechecksAccessAndAllowsOneCall(t *testing.T) {
	for _, revoked := range []bool{false, true} {
		calls := 0
		read := agent.ToolDefinition{Name: "read", Execute: func(context.Context, agent.ToolExecutionContext) (agent.ToolResult, error) {
			calls++
			return agent.ToolResult{}, nil
		}}
		base := agent.AgentDefinition{MaxTurns: 4, ToolResolver: func(ctx context.Context, _ agent.AgentSnapshot) ([]agent.ToolDefinition, error) {
			hint := CorrectionTool(ctx)
			if hint != "" && hint != read.Name {
				t.Fatal("unexpected selection hint", hint)
			}
			if hint != "" && revoked {
				return []agent.ToolDefinition{{Name: "another"}}, nil
			}
			return []agent.ToolDefinition{read, {Name: "another"}}, nil
		}}
		def := WithDraftCorrection(base, 0, func(_ context.Context, _ agent.AgentTurnContext, budget int) (DraftCorrection, error) {
			return DraftCorrection{Instruction: "Verify.", Tool: read.Name}, nil
		})
		ctx := t.Context()
		resolve := func() []agent.ToolDefinition {
			tools, err := def.ResolveTools(ctx, agent.AgentSnapshot{})
			if err != nil {
				t.Fatal(err)
			}
			return tools
		}
		if len(resolve()) != 2 {
			t.Fatal("premature restriction")
		}
		decision, err := def.FinishTurn(ctx, agent.AgentTurnContext{})
		if err != nil || decision.Action != agent.TurnActionContinue {
			t.Fatal(decision, err)
		}
		tools := resolve()
		if revoked {
			if len(tools) != 0 {
				t.Fatal("revoked tool exposed")
			}
		} else {
			if len(tools) != 1 || tools[0].Name != read.Name {
				t.Fatal("correction gained extra tools")
			}
			cached := resolve()
			if _, err := tools[0].Execute(ctx, agent.ToolExecutionContext{}); err != nil {
				t.Fatal(err)
			}
			if _, err := cached[0].Execute(ctx, agent.ToolExecutionContext{}); err == nil || calls != 1 || len(resolve()) != 0 {
				t.Fatal("repeated execution", calls, err)
			}
		}
		if _, err := def.FinishTurn(ctx, agent.AgentTurnContext{}); err == nil {
			t.Fatal("second correction accepted")
		}
	}
}

func TestDraftCorrectionPreservesHooksAndTimeReserve(t *testing.T) {
	stopped := errors.New("stopped")
	checked := 0
	base := agent.AgentDefinition{MaxTurns: 3, FinishTurn: func(context.Context, agent.AgentTurnContext) (agent.AgentTurnDecision, error) {
		return agent.AgentTurnDecision{}, stopped
	}}
	review := func(ctx context.Context, turn agent.AgentTurnContext, budget int) (DraftCorrection, error) {
		checked++
		if budget != 0 {
			t.Fatal("deadline ignored", budget)
		}
		return DraftCorrection{Instruction: "revise"}, nil
	}
	def := WithDraftCorrection(base, time.Minute, review)
	if _, err := def.FinishTurn(t.Context(), agent.AgentTurnContext{}); !errors.Is(err, stopped) || checked != 0 {
		t.Fatal(err, checked)
	}
	base.FinishTurn = nil
	def = WithDraftCorrection(base, time.Minute, review)
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if _, err := def.FinishTurn(ctx, agent.AgentTurnContext{}); err == nil || checked != 1 {
		t.Fatal(err, checked)
	}
}

func TestDraftCorrectionTextOnly(t *testing.T) {
	for _, dynamic := range []bool{true, false} {
		model := agent.StreamFunc(func(_ context.Context, req agent.ModelRequest) (agent.AssistantStream, error) {
			if !strings.HasPrefix(req.SystemPrompt, "original") || !strings.HasSuffix(req.SystemPrompt, "revise") {
				t.Fatal(req.SystemPrompt)
			}
			return offlineAnswer("ready"), nil
		})
		base := agent.AgentDefinition{Tools: []agent.ToolDefinition{{Name: "other"}}}
		if dynamic {
			base.ModelResolver = func(context.Context, agent.ModelRef, agent.AgentSnapshot) (agent.StreamModel, error) {
				return model, nil
			}
		} else {
			base.Model = model
		}
		def := WithDraftCorrection(base, 0, func(context.Context, agent.AgentTurnContext, int) (DraftCorrection, error) {
			return DraftCorrection{Instruction: "revise"}, nil
		})
		ctx := t.Context()
		if _, err := def.FinishTurn(ctx, agent.AgentTurnContext{}); err != nil {
			t.Fatal(err)
		}
		if tools, err := def.ResolveTools(ctx, agent.AgentSnapshot{}); err != nil || len(tools) != 0 {
			t.Fatal(tools, err)
		}
		wrapped, _, err := def.ResolveModel(ctx, agent.AgentSnapshot{})
		if err != nil {
			t.Fatal(err)
		}
		stream, err := wrapped.Stream(ctx, agent.ModelRequest{SystemPrompt: "original"})
		if err != nil {
			t.Fatal(err)
		}
		stream.Close()
	}
}
