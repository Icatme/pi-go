package superagent

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/Icatme/pi-go/agent"
)

func TestSuperAgentWaitingApprovalOutcome(t *testing.T) {
	dir := t.TempDir()
	var seenReport *Report
	route := func(_ context.Context, job MainJob) (MainOutcome, error) {
		switch job.Input.Kind {
		case "user":
			return MainOutcome{Decision: MainDecision{Action: "new"}, Snapshot: job.Snapshot}, nil
		case "worker_result":
			seenReport = job.Input.Report
			return MainOutcome{Decision: MainDecision{Action: "reply", Text: job.Input.Report.Text}, Snapshot: job.Snapshot}, nil
		default:
			return MainOutcome{Decision: MainDecision{Action: "ignore"}, Snapshot: job.Snapshot}, nil
		}
	}
	work := func(_ context.Context, job Job) (Outcome, error) {
		return Outcome{
			Status:   "waiting_approval",
			Summary:  "CRM follow-up draft ready; awaiting approval.",
			Snapshot: agent.AgentSnapshot{SessionID: job.TaskID},
			Receipts: []ToolReceipt{{Token: 1, Domain: "agent", CallID: "disc-1", ToolName: "discover_tools", Completed: true}},
		}, nil
	}

	sa, err := OpenMain(t.Context(), filepath.Join(dir, "approval.jsonl"), 1, route, work)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sa.Close() }()

	accepted, err := sa.Submit(Trigger{ID: "evt-1", Source: "chat", Thread: "t-1", Kind: "request", Text: "create follow-up"})
	if err != nil || !accepted {
		t.Fatalf("submit: accepted=%t err=%v", accepted, err)
	}
	if err := sa.WaitIdle(t.Context()); err != nil {
		t.Fatal(err)
	}

	if seenReport == nil || seenReport.Status != "waiting_approval" || seenReport.NeedsReview {
		t.Fatalf("unexpected main report: %+v", seenReport)
	}
	view := sa.Status()
	if len(view.Tasks) != 1 || view.Tasks[0].Status != "waiting_approval" {
		t.Fatalf("unexpected task status: %+v", view.Tasks)
	}
	replies := sa.Replies()
	if len(replies) != 1 || replies[0].Report == nil || replies[0].Report.Status != "waiting_approval" {
		t.Fatalf("unexpected replies: %+v", replies)
	}
}
