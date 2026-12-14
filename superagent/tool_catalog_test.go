package superagent

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/Icatme/pi-go/agent"
	"github.com/Icatme/pi-go/pkg/pigo"
)

func TestToolCatalogPlansWholeBundles(t *testing.T) {
	group := ToolSelection{Name: "files"}
	skill := ToolSelection{Name: "files", Skill: true}
	large := ToolSelection{Name: "other"}
	c := ToolCatalog{
		Bytes: map[string]int{"list": 1, "read": 2, "write": 3, "search": 4, "status": 1},
		Bundles: map[ToolSelection][]string{
			group: {"list", "read", "read"},
			skill: {"read", "write"},
			large: {"status", "search"},
		},
		Pinned:   []string{"list", "absent"},
		Defaults: []string{"search", "status"},
	}
	for _, limit := range [][2]int{{4, 7}, {4, 100}, {40, 7}} {
		step, err := c.Plan(limit[0], limit[1], []ToolSelection{skill, large, skill}, []ToolSelection{group})
		last := "status"
		if limit[1] >= 10 {
			last = "search"
		}
		if err != nil || !slices.Equal(step.Names, []string{"list", "read", "write", last}) ||
			!slices.Equal(step.Active, []ToolSelection{skill, group}) || !slices.Equal(step.Omitted, []ToolSelection{large}) {
			t.Fatal(step, err)
		}
		// Recompute from the new snapshot. A formerly visible skill must
		// neither load its old tools nor appear in omission diagnostics.
		revoked := c
		revoked.Bundles = map[ToolSelection][]string{group: {"list", "read"}}
		after, err := revoked.Plan(3, 4, nil, step.Active)
		if err != nil || !slices.Equal(after.Names, []string{"list", "read", "status"}) ||
			!slices.Equal(after.Active, []ToolSelection{group}) || len(after.Omitted) != 0 {
			t.Fatal(after, err)
		}
	}
}

func TestToolCatalogBoundaries(t *testing.T) {
	tool := agent.ToolDefinition{Name: "tool", Description: "<example>", Parameters: map[string]any{"type": "object"},
		OutputSchema: map[string]any{"type": "string"}, ConstrainedSampling: &pigo.ToolConstrainedSampling{Type: "text"},
		MaxArgumentBytes: 256, Label: "host-only"}
	raw, _ := json.Marshal(agent.ToolDeclaration{Name: tool.Name, Description: tool.Description, Parameters: tool.Parameters,
		OutputSchema: tool.OutputSchema, ConstrainedSampling: tool.ConstrainedSampling})
	n, err := ToolDeclarationBytes(tool)
	if err != nil || n != len(raw) {
		t.Fatal(n, err)
	}
	c := ToolCatalog{Bytes: map[string]int{"tool": n}, Pinned: []string{"tool"}}
	if p, err := c.Plan(1, n, nil, nil); err != nil || len(p.Names) != 1 {
		t.Fatal(p, err)
	}
	for _, limit := range [][2]int{{0, n}, {1, n - 1}} {
		if p, err := c.Plan(limit[0], limit[1], nil, nil); !errors.Is(err, ErrToolBudget) || len(p.Names) != 0 {
			t.Fatal(p, err)
		}
	}
	b := ToolSelection{Name: "mixed"}
	c.Bundles = map[ToolSelection][]string{b: {"tool", "unavailable"}}
	if p, err := c.Plan(2, 2*n, []ToolSelection{b}, nil); err == nil || len(p.Names) != 0 {
		t.Fatal("partial group", p)
	}
}
