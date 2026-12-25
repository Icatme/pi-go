package session

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/Icatme/pi-go/agent"
)

const (
	// TurnContextCustomType stores immutable per-turn dynamic context blocks
	// inside standard v2 session JSONL logs.
	TurnContextCustomType = "agent.turn_context.v1"
	maxTurnContextBytes   = 256 << 10
	maxTurnContextBlocks  = 32
)

// TurnContextBlock is one immutable reference block frozen for a specific
// conversation turn (for example recalled memories or environment facts).
type TurnContextBlock struct {
	Kind    string `json:"kind"`
	Content string `json:"content"`
}

// TurnContextData binds frozen dynamic context blocks to one message entry ID
// on a session branch so replaying history preserves stable prompt prefixes.
type TurnContextData struct {
	TargetEntryID string             `json:"target_entry_id"`
	Blocks        []TurnContextBlock `json:"blocks"`
}

func invalidTurnContext(format string, args ...any) error {
	return sessionError(ErrorInvalidEntry, fmt.Sprintf(format, args...), nil)
}

func validateTurnContextData(data TurnContextData) ([]byte, error) {
	if strings.TrimSpace(data.TargetEntryID) == "" || len(data.TargetEntryID) > 256 || !utf8.ValidString(data.TargetEntryID) {
		return nil, invalidTurnContext("turn context requires a valid target_entry_id")
	}
	if len(data.Blocks) == 0 || len(data.Blocks) > maxTurnContextBlocks {
		return nil, invalidTurnContext("turn context must have 1-%d blocks", maxTurnContextBlocks)
	}
	for i, block := range data.Blocks {
		if strings.TrimSpace(block.Kind) == "" || len(block.Kind) > 128 || !utf8.ValidString(block.Kind) {
			return nil, invalidTurnContext("turn context block %d has invalid kind", i)
		}
		if strings.TrimSpace(block.Content) == "" || !utf8.ValidString(block.Content) {
			return nil, invalidTurnContext("turn context block %d has invalid content", i)
		}
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return nil, invalidTurnContext("encode turn context: %v", err)
	}
	if len(raw) > maxTurnContextBytes {
		return nil, invalidTurnContext("turn context exceeds %d bytes", maxTurnContextBytes)
	}
	return raw, nil
}

// AppendTurnContext durably freezes dynamic context blocks for target_entry_id
// on lane without mutating earlier turns.
func (s *Session) AppendTurnContext(lane string, data TurnContextData) (Entry, error) {
	raw, err := validateTurnContextData(data)
	if err != nil {
		return Entry{}, err
	}
	return s.AppendCustomJSON(lane, TurnContextCustomType, raw)
}

// TurnContexts returns frozen per-turn dynamic context records visible on lane,
// keyed by TargetEntryID.
func (s State) TurnContexts(lane string) (map[string]TurnContextData, error) {
	branch, err := s.Branch(lane)
	if err != nil {
		return nil, err
	}
	return turnContextsFromBranch(branch)
}

func turnContextsFromBranch(branch []Entry) (map[string]TurnContextData, error) {
	out := make(map[string]TurnContextData)
	for _, entry := range branch {
		if entry.Type != EntryTypeCustom || entry.Custom == nil || entry.Custom.CustomType != TurnContextCustomType {
			continue
		}
		var data TurnContextData
		if err := decodeStrictJSON(entry.Custom.Payload, &data); err != nil {
			return nil, corruptLog("invalid turn context entry %q: %v", entry.ID, err)
		}
		if _, err := validateTurnContextData(data); err != nil {
			return nil, corruptLog("invalid turn context entry %q: %v", entry.ID, err)
		}
		copied := TurnContextData{
			TargetEntryID: data.TargetEntryID,
			Blocks:        append([]TurnContextBlock(nil), data.Blocks...),
		}
		out[copied.TargetEntryID] = copied
	}
	return out, nil
}

// ContextWithTurnContexts projects the effective branch context while placing
// each frozen TurnContextData deterministically ahead of its target message.
// Earlier turns retain their original frozen context so prompt prefixes stay
// byte-stable as newer turns inject different dynamic facts.
func (s State) ContextWithTurnContexts(lane string) (Context, error) {
	branch, err := s.Branch(lane)
	if err != nil {
		return Context{}, err
	}
	frozen, err := turnContextsFromBranch(branch)
	if err != nil {
		return Context{}, err
	}
	start := 0
	var summary string
	var retained []agent.Message
	for i := len(branch) - 1; i >= 0; i-- {
		if branch[i].Type == EntryTypeCompaction && branch[i].Compaction != nil {
			summary = branch[i].Compaction.Summary
			retained = cloneMessages(branch[i].Compaction.RetainedTail)
			start = i + 1
			break
		}
	}
	messages := make([]agent.Message, 0, len(retained)+len(branch)-start)
	messages = append(messages, retained...)
	for _, entry := range branch[start:] {
		if entry.Type != EntryTypeMessage || entry.Message == nil {
			continue
		}
		if ctxData, ok := frozen[entry.ID]; ok {
			messages = append(messages, formatTurnContextMessage(ctxData))
		}
		messages = append(messages, cloneMessage(*entry.Message))
	}
	return Context{Summary: summary, Messages: messages}, nil
}

func formatTurnContextMessage(data TurnContextData) agent.Message {
	var b strings.Builder
	for i, block := range data.Blocks {
		if i > 0 {
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, "[%s]\n%s", block.Kind, block.Content)
	}
	msg := agent.NewUserTextMessage(b.String())
	msg.Metadata = map[string]any{
		"session.turn_context_target": data.TargetEntryID,
	}
	return msg
}
