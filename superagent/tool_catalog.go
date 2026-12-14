package superagent

import (
	"encoding/json"
	"errors"

	"github.com/Icatme/pi-go/agent"
)

// ToolSelection identifies a tool group or a skill. These have separate
// namespaces even when they use the same name.
type ToolSelection struct {
	Name  string
	Skill bool
}

// ToolCatalog is one authorized snapshot. The host measures declarations
// once, rebuilds the visible costs and bundles after authorization changes,
// and retains the original guarded executors. Missing pins and defaults are
// ignored. Each bundle must name only tools in this snapshot.
type ToolCatalog struct {
	Bytes    map[string]int
	Bundles  map[ToolSelection][]string
	Pinned   []string
	Defaults []string
}

// ToolDeclarationBytes measures the JSON declaration without executable
// functions or local metadata. It is independent of the model's token limit.
func ToolDeclarationBytes(t agent.ToolDefinition) (int, error) {
	raw, err := json.Marshal(agent.ToolDeclaration{
		Name: t.Name, Description: t.Description, Parameters: t.Parameters,
		OutputSchema: t.OutputSchema, ConstrainedSampling: t.ConstrainedSampling,
	})
	return len(raw), err
}

// ToolPlan orders the definitions for the next model step. Save Active only
// after the host accepts the plan. Omitted contains visible bundles displaced
// by the count or byte limit, never selections absent from the snapshot.
type ToolPlan struct {
	Names   []string
	Active  []ToolSelection
	Omitted []ToolSelection
}

var ErrToolBudget = errors.New("superagent: pinned tools exceed the declaration budget")

// Plan admits pins first, then whole requested bundles, previous selections,
// and finally individual defaults. Shared tools count once. Names in previous
// do not grant access and unrecognized selections have no effect.
func (c ToolCatalog) Plan(maxTools, maxBytes int, requested, previous []ToolSelection) (ToolPlan, error) {
	var plan ToolPlan
	if maxTools < 0 || maxBytes < 0 {
		return plan, ErrToolBudget
	}
	for name, size := range c.Bytes {
		if name == "" || size <= 0 {
			return plan, errors.New("superagent: invalid tool declaration cost")
		}
	}
	selected := make(map[string]bool)
	// Roll back just this bundle if the next tool would exceed either
	// budget. Subtracting from remaining bytes also avoids integer overflow.
	include := func(names []string) bool {
		start, remaining := len(plan.Names), maxBytes
		for _, name := range names {
			size := c.Bytes[name]
			if selected[name] || size == 0 {
				continue
			}
			if len(plan.Names) == maxTools || size > remaining {
				for _, added := range plan.Names[start:] {
					delete(selected, added)
				}
				plan.Names = plan.Names[:start]
				return false
			}
			selected[name] = true
			remaining -= size
			plan.Names = append(plan.Names, name)
		}
		maxBytes = remaining
		return true
	}
	if !include(c.Pinned) {
		return ToolPlan{}, ErrToolBudget
	}
	seen := make(map[ToolSelection]bool)
	for _, queue := range [][]ToolSelection{requested, previous} {
		for _, choice := range queue {
			names := c.Bundles[choice]
			if seen[choice] || len(names) == 0 {
				continue
			}
			seen[choice] = true
			for _, name := range names {
				if c.Bytes[name] == 0 || choice.Name == "" {
					return ToolPlan{}, errors.New("superagent: invalid tool bundle")
				}
			}
			if include(names) {
				plan.Active = append(plan.Active, choice)
			} else {
				plan.Omitted = append(plan.Omitted, choice)
			}
		}
	}
	for _, name := range c.Defaults {
		include([]string{name})
	}
	return plan, nil
}
