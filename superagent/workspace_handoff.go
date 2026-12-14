package superagent

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// WorkspaceHandoff is a proposed handoff from a main assistant. Task and
// Upload are independent, host-issued positive references. Omitted fields
// serialize as explicit nulls on the strict wire. A handoff grants no access.
type WorkspaceHandoff struct {
	Task         *int64   `json:"task"`
	Upload       *int64   `json:"upload"`
	Mode         string   `json:"mode"`
	Deliverables []string `json:"deliverables"`
	Parallel     *bool    `json:"parallel"`
}

// ParseWorkspaceHandoff checks the complete strict wire shape, including
// explicit nulls, before considering a correction. An unrelated payload or
// ambiguous key must not become a handoff. Use the tool schema to verify
// offered references and Normalize to validate combinations before execution.
func ParseWorkspaceHandoff(raw []byte, maxBytes int) (WorkspaceHandoff, bool) {
	var proposal WorkspaceHandoff
	var fields map[string]json.RawMessage
	// A null array is valid, but encoding/json would silently turn a null
	// element into an empty string when decoding directly into []string.
	var labels []*string
	if !ValidToolArguments(raw, maxBytes) || json.Unmarshal(raw, &fields) != nil || len(fields) != 5 ||
		json.Unmarshal(fields["task"], &proposal.Task) != nil || json.Unmarshal(fields["upload"], &proposal.Upload) != nil ||
		json.Unmarshal(fields["mode"], &proposal.Mode) != nil || proposal.Mode == "" ||
		json.Unmarshal(fields["parallel"], &proposal.Parallel) != nil || json.Unmarshal(fields["deliverables"], &labels) != nil {
		return WorkspaceHandoff{}, false
	}
	if labels != nil {
		proposal.Deliverables = make([]string, len(labels))
		for i, label := range labels {
			if label == nil {
				return WorkspaceHandoff{}, false
			}
			proposal.Deliverables[i] = *label
		}
	}
	return proposal, true
}

// WorkspaceLimits controls both declaration and validation of analysis
// plans. More than MaxSequential items require parallel execution.
type WorkspaceLimits struct {
	MaxDeliverables int
	MaxLabelRunes   int
	MaxSequential   int
}

// ReferenceParameter restricts one field to an immutable snapshot of
// eligible references. With no candidates the caller must mark this
// null-only field required before applying strictschema.
func ReferenceParameter(refs []int64, description string) map[string]any {
	if len(refs) == 0 {
		return map[string]any{"type": "null", "enum": []any{nil}, "description": "No eligible reference. Use null."}
	}
	return map[string]any{"type": "integer", "enum": slices.Clone(refs), "minimum": 1, "description": description}
}

// Parameters returns the workspace tool's closed schema before conversion
// to strict wire format. Supply only references allowed for this action.
func (l WorkspaceLimits) Parameters(tasks, uploads []int64) map[string]any {
	required := []string{"mode"}
	if len(tasks) == 0 {
		required = append(required, "task")
	}
	if len(uploads) == 0 {
		required = append(required, "upload")
	}
	return map[string]any{
		"type": "object", "additionalProperties": false, "required": required,
		"properties": map[string]any{
			"task":   ReferenceParameter(tasks, "Copy an eligible task reference only to continue a task."),
			"upload": ReferenceParameter(uploads, "Copy an eligible upload reference only for the requested file."),
			"mode":   map[string]any{"type": "string", "enum": []string{"conversation", "analysis", "inquiry"}},
			"deliverables": map[string]any{
				"type": "array", "description": "Analysis only. Use distinct single-line labels, grouping dependent steps together.",
				"minItems": 1, "maxItems": l.MaxDeliverables, "uniqueItems": true,
				"items": map[string]any{"type": "string", "minLength": 1, "maxLength": l.MaxLabelRunes},
			},
			"parallel": map[string]any{"type": "boolean", "description": fmt.Sprintf("Use true only for at least two independent analysis deliverables. More than %d run in parallel automatically. Otherwise use null.", l.MaxSequential)},
		},
	}
}

// Normalize validates the mode and cross-field constraints after schema
// validation. The caller still rechecks live authority and reference identity.
func (l WorkspaceLimits) Normalize(h WorkspaceHandoff) (WorkspaceHandoff, bool) {
	var invalid WorkspaceHandoff
	if l.MaxDeliverables < 1 || l.MaxLabelRunes < 1 || l.MaxSequential < 1 || h.Task != nil && *h.Task <= 0 || h.Upload != nil && *h.Upload <= 0 {
		return invalid, false
	}
	switch h.Mode {
	case "inquiry":
		if h.Task != nil || h.Upload != nil {
			return invalid, false
		}
		fallthrough
	case "conversation":
		if h.Deliverables != nil || h.Parallel != nil {
			return invalid, false
		}
	case "analysis":
		n := len(h.Deliverables)
		if n > l.MaxDeliverables || n == 0 && h.Deliverables != nil {
			return invalid, false
		}
		parallel := n > l.MaxSequential || h.Parallel != nil && *h.Parallel
		if parallel && n < 2 {
			return invalid, false
		}
		if parallel || h.Parallel != nil {
			h.Parallel = &parallel
		}
		h.Deliverables = slices.Clone(h.Deliverables)
		for i, item := range h.Deliverables {
			label := strings.TrimSpace(item)
			if label == "" || !utf8.ValidString(item) || strings.ContainsAny(item, "\x00\r\n") || utf8.RuneCountInString(item) > l.MaxLabelRunes {
				return invalid, false
			}
			for _, previous := range h.Deliverables[:i] {
				if strings.EqualFold(previous, label) {
					return invalid, false
				}
			}
			h.Deliverables[i] = label
		}
	default:
		return invalid, false
	}
	return h, true
}
