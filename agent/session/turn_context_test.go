package session

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/Icatme/pi-go/agent"
)

func TestTurnContextFreezePreservesPrefixAcrossTurnsAndReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.jsonl")
	storage, err := CreateJSONLStorage(path, Header{ID: "turn-ctx-1"})
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(storage, Options{})
	if err != nil {
		t.Fatal(err)
	}

	u1, err := s.AppendMessage(MainLane, agent.NewUserTextMessage("first question"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AppendTurnContext(MainLane, TurnContextData{
		TargetEntryID: u1.ID,
		Blocks:        []TurnContextBlock{{Kind: "memory", Content: "Customer A prefers email"}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AppendMessage(MainLane, agent.Message{Role: agent.RoleAssistant, Parts: []agent.Part{agent.NewTextPart("first answer")}}); err != nil {
		t.Fatal(err)
	}

	state1, err := s.State()
	if err != nil {
		t.Fatal(err)
	}
	ctx1, err := state1.ContextWithTurnContexts(MainLane)
	if err != nil {
		t.Fatal(err)
	}
	if len(ctx1.Messages) != 3 || !strings.Contains(ctx1.Messages[0].Parts[0].Text, "Customer A prefers email") || ctx1.Messages[1].Parts[0].Text != "first question" {
		t.Fatalf("unexpected turn 1 projected messages: %+v", ctx1.Messages)
	}

	// Turn 2 freezes completely different dynamic memory; Turn 1's prefix must stay identical.
	u2, err := s.AppendMessage(MainLane, agent.NewUserTextMessage("second question"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AppendTurnContext(MainLane, TurnContextData{
		TargetEntryID: u2.ID,
		Blocks:        []TurnContextBlock{{Kind: "memory", Content: "Customer B renewal due Friday"}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	// Reopen from JSONL and verify frozen contexts survive restart and keep prefix stable.
	reopenedStorage, err := OpenJSONLStorage(path)
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := New(reopenedStorage, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reopened.Close() }()

	state2, err := reopened.State()
	if err != nil {
		t.Fatal(err)
	}
	ctx2, err := state2.ContextWithTurnContexts(MainLane)
	if err != nil {
		t.Fatal(err)
	}
	if len(ctx2.Messages) != 5 {
		t.Fatalf("expected 5 projected messages after turn 2, got %d", len(ctx2.Messages))
	}
	for i := 0; i < 3; i++ {
		if ctx2.Messages[i].Parts[0].Text != ctx1.Messages[i].Parts[0].Text {
			t.Fatalf("prefix drifted at index %d: %q vs %q", i, ctx1.Messages[i].Parts[0].Text, ctx2.Messages[i].Parts[0].Text)
		}
	}
	if !strings.Contains(ctx2.Messages[3].Parts[0].Text, "Customer B renewal due Friday") || ctx2.Messages[4].Parts[0].Text != "second question" {
		t.Fatalf("unexpected turn 2 projected tail: %+v", ctx2.Messages[3:])
	}
}
