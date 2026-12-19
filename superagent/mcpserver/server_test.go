package mcpserver_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"github.com/Icatme/pi-go/superagent"
	"github.com/Icatme/pi-go/superagent/mcpserver"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func connectClient(t *testing.T, srv *mcp.Server) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	st, ct := mcp.NewInMemoryTransports()
	serverSession, err := srv.Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = serverSession.Close() })
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1.0.0"}, nil)
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func TestMCPServerReadOnlyAndOptInSubmit(t *testing.T) {
	ctx := context.Background()
	sa, err := superagent.OpenMain(ctx, filepath.Join(t.TempDir(), "mcp.jsonl"), 1,
		func(_ context.Context, job superagent.MainJob) (superagent.MainOutcome, error) {
			if job.Input.Kind == "user" {
				return superagent.MainOutcome{Decision: superagent.MainDecision{Action: "new"}}, nil
			}
			return superagent.MainOutcome{Decision: superagent.MainDecision{Action: "ignore"}}, nil
		},
		func(_ context.Context, job superagent.Job) (superagent.Outcome, error) {
			return superagent.Outcome{Summary: "done:" + job.Trigger.ID}, nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sa.Close() }()

	// 1. Default read-only server does NOT expose superagent_submit.
	roSrv, err := mcpserver.New(mcpserver.Config{Coordinator: sa})
	if err != nil {
		t.Fatal(err)
	}
	roClient := connectClient(t, roSrv)
	listed, err := roClient.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(listed.Tools) != 2 {
		t.Fatalf("expected 2 read-only tools, got %d", len(listed.Tools))
	}

	// 2. Opt-in submit server enforces Authorize and host-owned Source.
	deny := false
	rwSrv, err := mcpserver.New(mcpserver.Config{
		Coordinator: sa,
		AllowSubmit: true,
		Source:      "mcp-external",
		MaxReports:  1,
		Authorize: func(_ context.Context, _ string) error {
			if deny {
				return errors.New("forbidden")
			}
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	rwClient := connectClient(t, rwSrv)

	res, err := rwClient.CallTool(ctx, &mcp.CallToolParams{
		Name: "superagent_submit",
		Arguments: map[string]any{
			"id":     "evt-1",
			"thread": "t-1",
			"text":   "run report",
		},
	})
	if err != nil || res.IsError {
		t.Fatalf("submit failed: err=%v res=%+v", err, res)
	}
	if err := sa.WaitIdle(ctx); err != nil {
		t.Fatal(err)
	}

	// Duplicate submit returns accepted=false, duplicate=true.
	res, err = rwClient.CallTool(ctx, &mcp.CallToolParams{
		Name: "superagent_submit",
		Arguments: map[string]any{
			"id":     "evt-1",
			"thread": "t-1",
			"text":   "run report",
		},
	})
	if err != nil || res.IsError {
		t.Fatalf("duplicate submit failed: err=%v res=%+v", err, res)
	}
	var subOut mcpserver.SubmitOutput
	raw, _ := json.Marshal(res.StructuredContent)
	if err := json.Unmarshal(raw, &subOut); err != nil || subOut.Accepted || !subOut.Duplicate {
		t.Fatalf("expected duplicate=true, got %+v (err=%v)", subOut, err)
	}

	// Status & reports read back public summary cleanly.
	statusRes, err := rwClient.CallTool(ctx, &mcp.CallToolParams{Name: "superagent_status"})
	if err != nil || statusRes.IsError {
		t.Fatalf("status failed: err=%v res=%+v", err, statusRes)
	}
	var stOut mcpserver.StatusOutput
	raw, _ = json.Marshal(statusRes.StructuredContent)
	if err := json.Unmarshal(raw, &stOut); err != nil || stOut.Total != 1 || len(stOut.Tasks) != 1 {
		t.Fatalf("unexpected status output: %+v err=%v", stOut, err)
	}

	repRes, err := rwClient.CallTool(ctx, &mcp.CallToolParams{
		Name:      "superagent_reports",
		Arguments: map[string]any{"cursor": 0, "limit": 1},
	})
	if err != nil || repRes.IsError {
		t.Fatalf("reports failed: err=%v res=%+v", err, repRes)
	}
	var repOut mcpserver.ReportsOutput
	raw, _ = json.Marshal(repRes.StructuredContent)
	if err := json.Unmarshal(raw, &repOut); err != nil || len(repOut.Reports) != 1 || repOut.Reports[0].Source != "mcp-external" || repOut.NextCursor != 1 {
		t.Fatalf("unexpected reports output: %+v err=%v", repOut, err)
	}

	// Authorization denial blocks tool call fail-closed.
	deny = true
	deniedRes, err := rwClient.CallTool(ctx, &mcp.CallToolParams{Name: "superagent_status"})
	if err == nil && (deniedRes == nil || !deniedRes.IsError) {
		t.Fatalf("expected denied tool error, got res=%+v", deniedRes)
	}
}
