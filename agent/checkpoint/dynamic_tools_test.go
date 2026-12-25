package checkpoint

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Icatme/pi-go/agent"
	"github.com/Icatme/pi-go/executionreceipt"
)

func dynamicFollowUpTool(description string, executed *atomic.Int32, commit bool) agent.ToolDefinition {
	return agent.ToolDefinition{
		Name:        "create_follow_up",
		Description: description,
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"customer": map[string]any{"type": "string"},
				"note":     map[string]any{"type": "string"},
			},
			"required":             []string{"customer", "note"},
			"additionalProperties": false,
		},
		Execute: func(ctx context.Context, _ agent.ToolExecutionContext) (agent.ToolResult, error) {
			executed.Add(1)
			if commit {
				executionreceipt.ReportLocalCommit(ctx)
			}
			return agent.ToolResult{Content: []agent.Part{agent.NewTextPart(`{"saved":true}`)}}, nil
		},
	}
}

func snapshotDiscoveredWriteGroup(snapshot agent.AgentSnapshot) bool {
	for _, msg := range snapshot.Messages {
		if msg.Role == agent.RoleTool && msg.ToolResult != nil && msg.ToolResult.ToolName == "discover_tools" && !msg.ToolResult.IsError {
			for _, part := range msg.ToolResult.Content {
				if strings.Contains(part.Text, `"crm_write"`) {
					return true
				}
			}
		}
	}
	return false
}

func dynamicTestResolver(authorized *atomic.Bool, writeDesc string, writeExecuted *atomic.Int32, commit bool) agent.ToolResolver {
	discover := agent.ToolDefinition{
		Name:        "discover_tools",
		Description: "Discover authorized tool groups",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"group": map[string]any{"type": "string"},
			},
			"required": []string{"group"},
		},
		Execute: func(_ context.Context, _ agent.ToolExecutionContext) (agent.ToolResult, error) {
			return agent.ToolResult{Content: []agent.Part{agent.NewTextPart(`{"loaded":["crm_write"]}`)}}, nil
		},
	}
	return func(_ context.Context, snapshot agent.AgentSnapshot) ([]agent.ToolDefinition, error) {
		tools := []agent.ToolDefinition{discover}
		if authorized.Load() && snapshotDiscoveredWriteGroup(snapshot) {
			tools = append(tools, dynamicFollowUpTool(writeDesc, writeExecuted, commit))
		}
		return tools, nil
	}
}

func TestDynamicToolsRestartApproveWithReceipts(t *testing.T) {
	store := NewMemoryStore()
	var authorized atomic.Bool
	authorized.Store(true)
	var writeExecuted atomic.Int32

	// Process 1: discover tool -> call discovered write tool -> suspend for approval.
	step1 := 0
	model1 := agent.StreamFunc(func(_ context.Context, req agent.ModelRequest) (agent.AssistantStream, error) {
		step1++
		switch step1 {
		case 1:
			return &dynamicTestStream{msg: agent.Message{
				Role:       agent.RoleAssistant,
				StopReason: agent.StopReasonToolUse,
				ToolCalls:  []agent.ToolCall{{ID: "disc-1", Name: "discover_tools", Arguments: json.RawMessage(`{"group":"crm_write"}`)}},
			}}, nil
		case 2:
			foundWrite := false
			for _, tool := range req.Tools {
				if tool.Name == "create_follow_up" {
					foundWrite = true
				}
			}
			if !foundWrite {
				return nil, errors.New("expected dynamically discovered create_follow_up in turn 2 tools")
			}
			return &dynamicTestStream{msg: agent.Message{
				Role:       agent.RoleAssistant,
				StopReason: agent.StopReasonToolUse,
				ToolCalls:  []agent.ToolCall{{ID: "write-1", Name: "create_follow_up", Arguments: json.RawMessage(`{"customer":"Acme","note":"Call Friday"}`)}},
			}}, nil
		default:
			return nil, errors.New("unexpected model call in process 1")
		}
	})

	policy := func(_ context.Context, req ToolApprovalRequest) (ApprovalRequirement, error) {
		if req.ToolName == "create_follow_up" {
			return ApprovalRequirement{Required: true, Message: "Confirm CRM follow-up creation"}, nil
		}
		return ApprovalRequirement{}, nil
	}

	runner1, err := NewRunner(RunnerConfig{
		Definition:        agent.AgentDefinition{Name: "crm-agent", Model: model1, ToolResolver: dynamicTestResolver(&authorized, "Create CRM follow-up v1", &writeExecuted, true)},
		DefinitionVersion: "dynamic-v1",
		Store:             store,
		ApprovalPolicy:    policy,
		AllowDynamicTools: true,
		MaxReceipts:       64,
	})
	if err != nil {
		t.Fatal(err)
	}

	stream1 := runner1.Run(t.Context(), "cp-dyn-1", agent.AgentSnapshot{}, []agent.Message{agent.NewUserTextMessage("Create follow-up for Acme")})
	for range stream1.Events() {
	}
	out1, err := stream1.Wait()
	if err != nil {
		t.Fatalf("run failed: %v", err)
	}
	if out1.Status != StatusInterrupted || !out1.Persisted || len(out1.Interrupts) != 1 || out1.Interrupts[0].Tool.ToolName != "create_follow_up" {
		t.Fatalf("unexpected interrupted outcome: %+v", out1)
	}
	if writeExecuted.Load() != 0 {
		t.Fatalf("write tool executed before approval: %d", writeExecuted.Load())
	}
	if len(out1.Receipts) != 1 || out1.Receipts[0].ToolName != "discover_tools" || !out1.Receipts[0].Completed {
		t.Fatalf("expected only discover_tools receipt before approval, got %+v", out1.Receipts)
	}

	// Process 2 (simulated restart): fresh Runner + fresh ToolResolver against the same store.
	model2 := agent.StreamFunc(func(_ context.Context, _ agent.ModelRequest) (agent.AssistantStream, error) {
		return &dynamicTestStream{msg: agent.Message{
			Role:       agent.RoleAssistant,
			StopReason: agent.StopReasonStop,
			Parts:      []agent.Part{agent.NewTextPart("Follow-up created for Acme.")},
		}}, nil
	})

	runner2, err := NewRunner(RunnerConfig{
		Definition:        agent.AgentDefinition{Name: "crm-agent", Model: model2, ToolResolver: dynamicTestResolver(&authorized, "Create CRM follow-up v1", &writeExecuted, true)},
		DefinitionVersion: "dynamic-v1",
		Store:             store,
		ApprovalPolicy:    policy,
		AllowDynamicTools: true,
		MaxReceipts:       64,
	})
	if err != nil {
		t.Fatal(err)
	}

	stream2 := runner2.Resume(t.Context(), "cp-dyn-1", ResumeParams{
		Decisions: map[InterruptID]ResumeDecision{
			out1.Interrupts[0].ID: {Action: DecisionActionApprove},
		},
	})
	for range stream2.Events() {
	}
	out2, err := stream2.Wait()
	if err != nil {
		t.Fatalf("resume failed: %v", err)
	}
	if out2.Status != StatusCompleted || !out2.Persisted || writeExecuted.Load() != 1 {
		t.Fatalf("unexpected completed outcome: status=%s persisted=%t executed=%d", out2.Status, out2.Persisted, writeExecuted.Load())
	}
	if len(out2.Receipts) != 2 || out2.Receipts[1].ToolName != "create_follow_up" || !out2.Receipts[1].Committed || !out2.Receipts[1].Completed {
		t.Fatalf("expected committed create_follow_up receipt, got %+v", out2.Receipts)
	}
	if out2.Receipts[0].Token != 1 || out2.Receipts[1].Token != 2 {
		t.Fatalf("expected monotonic unique receipt tokens [1, 2], got %+v", out2.Receipts)
	}
}

func TestDynamicToolsSchemaDriftInvalidatesStaleApproval(t *testing.T) {
	store := NewMemoryStore()
	var authorized atomic.Bool
	authorized.Store(true)
	var writeExecuted atomic.Int32

	step := 0
	model := agent.StreamFunc(func(_ context.Context, _ agent.ModelRequest) (agent.AssistantStream, error) {
		step++
		if step == 1 {
			return &dynamicTestStream{msg: agent.Message{
				Role:       agent.RoleAssistant,
				StopReason: agent.StopReasonToolUse,
				ToolCalls:  []agent.ToolCall{{ID: "disc-1", Name: "discover_tools", Arguments: json.RawMessage(`{"group":"crm_write"}`)}},
			}}, nil
		}
		return &dynamicTestStream{msg: agent.Message{
			Role:       agent.RoleAssistant,
			StopReason: agent.StopReasonToolUse,
			ToolCalls:  []agent.ToolCall{{ID: "write-1", Name: "create_follow_up", Arguments: json.RawMessage(`{"customer":"Acme","note":"Call"}`)}},
		}}, nil
	})
	policy := func(_ context.Context, req ToolApprovalRequest) (ApprovalRequirement, error) {
		return ApprovalRequirement{Required: req.ToolName == "create_follow_up", Message: "Confirm write"}, nil
	}

	runner1, err := NewRunner(RunnerConfig{
		Definition:        agent.AgentDefinition{Model: model, ToolResolver: dynamicTestResolver(&authorized, "Create CRM follow-up v1", &writeExecuted, true)},
		DefinitionVersion: "dynamic-v1",
		Store:             store,
		ApprovalPolicy:    policy,
		AllowDynamicTools: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	s1 := runner1.Run(t.Context(), "cp-drift", agent.AgentSnapshot{}, []agent.Message{agent.NewUserTextMessage("go")})
	for range s1.Events() {
	}
	out1, err := s1.Wait()
	if err != nil || out1.Status != StatusInterrupted {
		t.Fatalf("run: out=%+v err=%v", out1, err)
	}

	// On restart, dynamic tool description drifts -> old approval must NOT match!
	runner2, err := NewRunner(RunnerConfig{
		Definition:        agent.AgentDefinition{Model: model, ToolResolver: dynamicTestResolver(&authorized, "Create CRM follow-up v2 CHANGED", &writeExecuted, true)},
		DefinitionVersion: "dynamic-v1",
		Store:             store,
		ApprovalPolicy:    policy,
		AllowDynamicTools: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	s2 := runner2.Resume(t.Context(), "cp-drift", ResumeParams{
		Decisions: map[InterruptID]ResumeDecision{out1.Interrupts[0].ID: {Action: DecisionActionApprove}},
	})
	for range s2.Events() {
	}
	out2, err := s2.Wait()
	if err != nil {
		t.Fatalf("resume after drift failed unexpectedly: %v", err)
	}
	if out2.Status != StatusInterrupted || writeExecuted.Load() != 0 {
		t.Fatalf("expected re-interruption without execution on schema drift, got status=%s executed=%d", out2.Status, writeExecuted.Load())
	}
}

func TestDynamicToolsRevocationAndRejectOnResume(t *testing.T) {
	for _, tc := range []string{"revoked", "rejected"} {
		t.Run(tc, func(t *testing.T) {
			store := NewMemoryStore()
			var authorized atomic.Bool
			authorized.Store(true)
			var writeExecuted atomic.Int32

			step := 0
			model := agent.StreamFunc(func(_ context.Context, _ agent.ModelRequest) (agent.AssistantStream, error) {
				step++
				switch step {
				case 1:
					return &dynamicTestStream{msg: agent.Message{
						Role:       agent.RoleAssistant,
						StopReason: agent.StopReasonToolUse,
						ToolCalls:  []agent.ToolCall{{ID: "disc-1", Name: "discover_tools", Arguments: json.RawMessage(`{"group":"crm_write"}`)}},
					}}, nil
				case 2:
					return &dynamicTestStream{msg: agent.Message{
						Role:       agent.RoleAssistant,
						StopReason: agent.StopReasonToolUse,
						ToolCalls:  []agent.ToolCall{{ID: "write-1", Name: "create_follow_up", Arguments: json.RawMessage(`{"customer":"Acme","note":"Call"}`)}},
					}}, nil
				default:
					return &dynamicTestStream{msg: agent.Message{
						Role:       agent.RoleAssistant,
						StopReason: agent.StopReasonStop,
						Parts:      []agent.Part{agent.NewTextPart("Acknowledged.")},
					}}, nil
				}
			})
			policy := func(_ context.Context, req ToolApprovalRequest) (ApprovalRequirement, error) {
				return ApprovalRequirement{Required: req.ToolName == "create_follow_up"}, nil
			}
			runner1, err := NewRunner(RunnerConfig{
				Definition:        agent.AgentDefinition{Model: model, ToolResolver: dynamicTestResolver(&authorized, "v1", &writeExecuted, true)},
				DefinitionVersion: "dynamic-v1",
				Store:             store,
				ApprovalPolicy:    policy,
				AllowDynamicTools: true,
				MaxReceipts:       32,
			})
			if err != nil {
				t.Fatal(err)
			}
			s1 := runner1.Run(t.Context(), "cp-"+CheckpointID(tc), agent.AgentSnapshot{}, []agent.Message{agent.NewUserTextMessage("go")})
			for range s1.Events() {
			}
			out1, err := s1.Wait()
			if err != nil || out1.Status != StatusInterrupted {
				t.Fatalf("run: out=%+v err=%v", out1, err)
			}

			action := DecisionActionApprove
			if tc == "revoked" {
				authorized.Store(false)
			} else {
				action = DecisionActionReject
			}

			runner2, err := NewRunner(RunnerConfig{
				Definition:        agent.AgentDefinition{Model: model, ToolResolver: dynamicTestResolver(&authorized, "v1", &writeExecuted, true)},
				DefinitionVersion: "dynamic-v1",
				Store:             store,
				ApprovalPolicy:    policy,
				AllowDynamicTools: true,
				MaxReceipts:       32,
			})
			if err != nil {
				t.Fatal(err)
			}
			s2 := runner2.Resume(t.Context(), "cp-"+CheckpointID(tc), ResumeParams{
				Decisions: map[InterruptID]ResumeDecision{out1.Interrupts[0].ID: {Action: action, Reason: "not allowed"}},
			})
			for range s2.Events() {
			}
			out2, err := s2.Wait()
			if err != nil || out2.Status != StatusCompleted || writeExecuted.Load() != 0 {
				t.Fatalf("tc=%s: status=%s err=%v executed=%d", tc, out2.Status, err, writeExecuted.Load())
			}
			for _, r := range out2.Receipts {
				if r.ToolName == "create_follow_up" {
					t.Fatalf("unexpected write receipt on %s: %+v", tc, out2.Receipts)
				}
			}
		})
	}
}

func TestDynamicToolsRejectsChildToolsAtRuntime(t *testing.T) {
	store := NewMemoryStore()
	runner, err := NewRunner(RunnerConfig{
		Definition: agent.AgentDefinition{
			Model: agent.StreamFunc(func(_ context.Context, _ agent.ModelRequest) (agent.AssistantStream, error) {
				return &dynamicTestStream{msg: agent.Message{Role: agent.RoleAssistant, StopReason: agent.StopReasonStop, Parts: []agent.Part{agent.NewTextPart("ok")}}}, nil
			}),
			ToolResolver: func(_ context.Context, _ agent.AgentSnapshot) ([]agent.ToolDefinition, error) {
				return []agent.ToolDefinition{{Name: "code", ChildTools: []agent.ToolDefinition{}}}, nil
			},
		},
		DefinitionVersion: "dynamic-v1",
		Store:             store,
		AllowDynamicTools: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	s := runner.Run(t.Context(), "cp-child", agent.AgentSnapshot{}, []agent.Message{agent.NewUserTextMessage("hi")})
	for range s.Events() {
	}
	out, err := s.Wait()
	if err == nil || out.Status != StatusFailed {
		t.Fatalf("expected child tool to be rejected dynamically, got status=%s err=%v", out.Status, err)
	}
}

func TestCheckpointReceiptGuardedFailureBecomesIndeterminate(t *testing.T) {
	store := NewMemoryStore()
	var writeExecuted atomic.Int32
	step := 0
	model := agent.StreamFunc(func(_ context.Context, _ agent.ModelRequest) (agent.AssistantStream, error) {
		step++
		if step == 1 {
			return &dynamicTestStream{msg: agent.Message{
				Role:       agent.RoleAssistant,
				StopReason: agent.StopReasonToolUse,
				ToolCalls:  []agent.ToolCall{{ID: "write-1", Name: "create_follow_up", Arguments: json.RawMessage(`{"customer":"Acme","note":"Call"}`)}},
			}}, nil
		}
		return nil, errors.New("model unavailable after write")
	})
	policy := func(_ context.Context, req ToolApprovalRequest) (ApprovalRequirement, error) {
		return ApprovalRequirement{Required: req.ToolName == "create_follow_up"}, nil
	}
	runner, err := NewRunner(RunnerConfig{
		Definition:        agent.AgentDefinition{Model: model, Tools: []agent.ToolDefinition{dynamicFollowUpTool("v1", &writeExecuted, true)}},
		DefinitionVersion: "receipt-v1",
		Store:             store,
		ApprovalPolicy:    policy,
		MaxReceipts:       16,
	})
	if err != nil {
		t.Fatal(err)
	}
	s1 := runner.Run(t.Context(), "cp-indet", agent.AgentSnapshot{}, []agent.Message{agent.NewUserTextMessage("go")})
	for range s1.Events() {
	}
	out1, err := s1.Wait()
	if err != nil || out1.Status != StatusInterrupted {
		t.Fatalf("run: out=%+v err=%v", out1, err)
	}

	s2 := runner.Resume(t.Context(), "cp-indet", ResumeParams{
		Decisions: map[InterruptID]ResumeDecision{out1.Interrupts[0].ID: {Action: DecisionActionApprove}},
	})
	for range s2.Events() {
	}
	out2, err := s2.Wait()
	if !errors.Is(err, ErrOutcomeIndeterminate) || out2.Status != StatusIndeterminate {
		t.Fatalf("expected indeterminate after committed write + model failure, got status=%s err=%v", out2.Status, err)
	}
	if len(out2.Receipts) != 1 || out2.Receipts[0].ToolName != "create_follow_up" || !out2.Receipts[0].Committed {
		t.Fatalf("expected committed receipt preserved on indeterminate outcome, got %+v", out2.Receipts)
	}
}

func TestAppendReceiptsRebasesParentTokensAndCodecRejectsDuplicates(t *testing.T) {
	existing := []ToolReceipt{
		{Token: 1, Domain: "tool", CallID: "c1", ToolName: "discover", Completed: true},
		{Token: 2, ParentToken: 1, Domain: "tool", CallID: "c1-a", ToolName: "sub", Completed: true},
	}
	added := []ToolReceipt{
		{Token: 1, Domain: "tool", CallID: "c2", ToolName: "write", Committed: true, Completed: true},
		{Token: 2, ParentToken: 1, Domain: "tool", CallID: "c2-a", ToolName: "child", Completed: true},
	}
	combined := appendReceipts(existing, added)
	if len(combined) != 4 || combined[2].Token != 3 || combined[2].ParentToken != 0 || combined[3].Token != 4 || combined[3].ParentToken != 3 {
		t.Fatalf("unexpected rebased receipts: %+v", combined)
	}

	dupEnvelope := checkpointEnvelope{
		Kind:              checkpointEnvelopeKind,
		Version:           checkpointEnvelopeVersion,
		CheckpointID:      "cp-dup-receipt",
		DefinitionVersion: "v1",
		Revision:          1,
		Status:            StatusCompleted,
		Receipts: []ToolReceipt{
			{Token: 1, Domain: "tool", CallID: "c1", ToolName: "a", Completed: true},
			{Token: 1, Domain: "tool", CallID: "c2", ToolName: "b", Completed: true},
		},
	}
	if err := validateEnvelope(dupEnvelope); !errors.Is(err, ErrInvalidCheckpoint) {
		t.Fatalf("expected duplicate receipt token to fail validation, got %v", err)
	}
}

type dynamicTestStream struct {
	msg agent.Message
}

func (s *dynamicTestStream) Events() <-chan agent.AssistantEvent {
	ch := make(chan agent.AssistantEvent)
	close(ch)
	return ch
}
func (s *dynamicTestStream) Wait() (agent.Message, error) { return s.msg, nil }
func (s *dynamicTestStream) Close() error                 { return nil }
