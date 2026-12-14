package superagent

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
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
		var requests []agent.ModelRequest
		model := agent.StreamFunc(func(_ context.Context, req agent.ModelRequest) (agent.AssistantStream, error) {
			requests = append(requests, req)
			return offlineAnswer("ready"), nil
		})
		converted := 0
		base := agent.AgentDefinition{SystemPrompt: "original", Tools: []agent.ToolDefinition{{Name: "other"}},
			ConvertToLLM: func(ctx context.Context, messages []agent.Message) ([]agent.Message, error) {
				converted++
				return agent.DefaultConvertToLLM(ctx, messages)
			},
		}
		if dynamic {
			base.ModelResolver = func(context.Context, agent.ModelRef, agent.AgentSnapshot) (agent.StreamModel, error) {
				return model, nil
			}
		} else {
			base.Model = model
		}
		def := WithDraftCorrection(base, 0, func(_ context.Context, _ agent.AgentTurnContext, left int) (DraftCorrection, error) {
			if left == 0 {
				return DraftCorrection{}, nil
			}
			return DraftCorrection{Instruction: "revise"}, nil
		})
		runner, err := agent.NewRunner(def)
		if err != nil {
			t.Fatal(err)
		}
		run := runner.Query(t.Context(), "question")
		for range run.Events() {
		}
		snapshot, err := run.Wait()
		if err != nil || len(requests) != 2 || converted != 2 {
			t.Fatal(err, len(requests), converted)
		}
		if requests[0].SystemPrompt != "original" || len(requests[0].Tools) != 1 || len(requests[1].Tools) != 0 ||
			agent.GetCurrentSystemPrompt(snapshot.Messages) != "original" {
			t.Fatal("correction escaped its model request")
		}
		prompt := requests[1].SystemPrompt
		if !strings.HasPrefix(prompt, "original") || !strings.HasSuffix(prompt, "revise") || agent.GetCurrentSystemPrompt(requests[1].Messages) != prompt {
			t.Fatal("provider transcript and request prompt diverged", prompt)
		}
	}
}

func TestDraftCorrectionRespectsReviewDuration(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		def := WithDraftCorrection(agent.AgentDefinition{MaxTurns: 3}, 5*time.Second, func(_ context.Context, _ agent.AgentTurnContext, left int) (DraftCorrection, error) {
			if left != 2 {
				t.Fatal(left)
			}
			time.Sleep(6 * time.Second)
			return DraftCorrection{Instruction: "verify"}, nil
		})
		if decision, err := def.FinishTurn(ctx, agent.AgentTurnContext{}); !errors.Is(err, ErrDraftCorrectionBudget) || decision.Action != "" {
			t.Fatal("correction entered the deadline reserve", decision, err)
		}
		if def.ModelResolver != nil {
			t.Fatal("default provider was replaced")
		}
	})
}

func TestDraftCorrectionRejectsPersistentToolOverride(t *testing.T) {
	calls := 0
	base := agent.AgentDefinition{
		Tools: []agent.ToolDefinition{{Name: "other"}},
		Model: agent.StreamFunc(func(_ context.Context, req agent.ModelRequest) (agent.AssistantStream, error) {
			calls++
			return offlineAnswer("draft"), nil
		}),
		PrepareRequest: func(_ context.Context, in agent.PrepareRequestContext) (*agent.AgentLoopTurnUpdate, error) {
			if calls == 0 {
				return &agent.AgentLoopTurnUpdate{Context: &in.Context}, nil
			}
			return nil, nil
		},
	}
	def := WithDraftCorrection(base, 0, func(context.Context, agent.AgentTurnContext, int) (DraftCorrection, error) {
		return DraftCorrection{Instruction: "text only"}, nil
	})
	runner, err := agent.NewRunner(def)
	if err != nil {
		t.Fatal(err)
	}
	run := runner.Query(t.Context(), "question")
	for range run.Events() {
	}
	if _, err := run.Wait(); err == nil || calls != 1 {
		t.Fatal("retained tools reached a restricted turn", calls, err)
	}
}
