package superagent

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Icatme/pi-go/agent"
	"github.com/Icatme/pi-go/agent/strictschema"
)

func TestWorkspaceHandoffReferenceNamespaces(t *testing.T) {
	limits := WorkspaceLimits{MaxDeliverables: 5, MaxLabelRunes: 16, MaxSequential: 2}
	tasks, uploads := []int64{12}, []int64{5}
	populated := limits.Parameters(tasks, uploads)
	tasks[0], uploads[0] = 5, 12
	fresh, err := json.Marshal(WorkspaceHandoff{Mode: "conversation"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		schema map[string]any
		args   string
		valid  bool
	}{
		{populated, `{"task":12,"upload":5,"mode":"analysis","deliverables":null,"parallel":null}`, true},
		{populated, `{"task":5,"upload":12,"mode":"analysis","deliverables":null,"parallel":null}`, false},
		{limits.Parameters(nil, nil), string(fresh), true},
		{limits.Parameters(nil, nil), `{"task":12,"upload":null,"mode":"conversation","deliverables":null,"parallel":null}`, false},
		{limits.Parameters(nil, nil), `{"task":null,"mode":"conversation","deliverables":null,"parallel":null}`, false},
	} {
		schema, err := strictschema.New(tc.schema, strictschema.Options{})
		if err != nil {
			t.Fatal(err)
		}
		called := false
		tool := agent.ToolDefinition{Name: "handoff", Parameters: schema.Parameters(), Execute: func(context.Context, agent.ToolExecutionContext) (agent.ToolResult, error) {
			called = true
			return agent.ToolResult{}, nil
		}}
		result := agent.RunToolCall(t.Context(), agent.ToolCall{ID: "request", Name: tool.Name, Arguments: json.RawMessage(tc.args)}, agent.RunToolCallOptions{Tools: []agent.ToolDefinition{tool}})
		if called != tc.valid || result.IsError == tc.valid {
			t.Fatal(tc.args, result.Err)
		}
	}
}

func TestParseWorkspaceHandoffBeforeCorrection(t *testing.T) {
	for _, raw := range []string{
		`{"query":"text"}`,
		`{"task":null,"upload":null,"mode":"analysis","parallel":true}`,
		`{"task":1,"Task":2,"upload":null,"mode":"analysis","parallel":null}`,
		`{"task":1,"task":2,"upload":null,"mode":"analysis","parallel":null,"deliverables":null}`,
		`{"task":1,"upload":null,"mode":"analysis","parallel":null,"deliverables":null,"extra":null}`,
		`{"task":1,"upload":null,"mode":"analysis","parallel":null,"deliverables":["first",null]}`,
		`{"task":1,"upload":null,"mode":"analysis","parallel":null,"Deliverables":null}`,
	} {
		if _, ok := ParseWorkspaceHandoff([]byte(raw), 1024); ok {
			t.Fatal(raw)
		}
	}
	raw := []byte(`{"task":null,"upload":null,"mode":"conversation","parallel":false,"deliverables":null}`)
	if h, ok := ParseWorkspaceHandoff(raw, len(raw)); !ok || h.Parallel == nil || *h.Parallel {
		t.Fatal(h)
	}
	raw = []byte(`{"task":1,"upload":null,"mode":"analysis","parallel":null,"deliverables":[]}`)
	if h, ok := ParseWorkspaceHandoff(raw, len(raw)); !ok || h.Deliverables == nil || len(h.Deliverables) != 0 {
		t.Fatal("empty array must remain distinct from null", h)
	}
}

func TestWorkspaceHandoffPlan(t *testing.T) {
	limits := WorkspaceLimits{MaxDeliverables: 4, MaxLabelRunes: 5, MaxSequential: 2}
	yes, no := true, false
	positive, zero, negative := int64(3), int64(0), int64(-1)
	items := []string{" Q ", "R", "S"}
	got, ok := limits.Normalize(WorkspaceHandoff{Mode: "analysis", Deliverables: items, Parallel: &no})
	if !ok || got.Parallel == nil || !*got.Parallel || got.Deliverables[0] != "Q" || items[0] != " Q " || no {
		t.Fatal("lost or modified plan", got)
	}
	for _, h := range []WorkspaceHandoff{
		{}, {Mode: "inquiry", Task: &positive}, {Mode: "inquiry", Upload: &positive},
		{Mode: "conversation", Task: &negative}, {Mode: "conversation", Upload: &zero}, {Mode: "conversation", Parallel: &no},
		{Mode: "analysis", Deliverables: []string{}}, {Mode: "analysis", Parallel: &yes},
		{Mode: "analysis", Deliverables: []string{"one"}, Parallel: &yes},
		{Mode: "analysis", Deliverables: []string{"one", "ONE "}},
		{Mode: "analysis", Deliverables: []string{"1", "2", "3", "4", "5"}},
		{Mode: "analysis", Deliverables: []string{"longer"}},
		{Mode: "analysis", Deliverables: []string{" "}},
		{Mode: "analysis", Deliverables: []string{"\nfoo"}},
		{Mode: "analysis", Deliverables: []string{"\x00"}},
		{Mode: "analysis", Deliverables: []string{"\xff"}},
	} {
		if _, ok := limits.Normalize(h); ok {
			t.Fatalf("invalid handoff accepted: %#v", h)
		}
	}
}
