// Package mcpserver exposes bounded, opt-in SuperAgent coordinator views and
// optional trigger submission over the official Model Context Protocol Go SDK.
//
// Read tools expose only public task summaries and public reports—never private
// Worker transcripts, raw tool outputs or credentials. Trigger submission is
// disabled by default and requires explicit opt-in plus a fixed host Source.
package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/Icatme/pi-go/superagent"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	defaultMaxTasks   = 64
	defaultMaxReports = 32
	maxAllowedLimit   = 128
	maxSubmitBytes    = 64 << 10
)

// Coordinator is the minimal surface exposed by mcpserver. *superagent.SuperAgent
// implements it directly; multi-tenant hosts may supply a request-scoped wrapper.
type Coordinator interface {
	Status() superagent.View
	ReportsSince(cursor int) []superagent.Report
	Submit(superagent.Trigger) (bool, error)
}

var _ Coordinator = (*superagent.SuperAgent)(nil)

// Config controls which SuperAgent capabilities are exposed via MCP.
type Config struct {
	// Name and Version identify the MCP server implementation.
	Name    string
	Version string
	// Coordinator supplies status, public reports and optional submission.
	Coordinator Coordinator
	// Authorize optionally verifies live caller authority before each tool call.
	// Returning a non-nil error rejects execution fail-closed.
	Authorize func(ctx context.Context, tool string) error
	// AllowSubmit registers the superagent_submit tool when true. Default false.
	AllowSubmit bool
	// Source is the host-owned Trigger.Source enforced for superagent_submit.
	// Required when AllowSubmit is true; cannot be "superagent.background".
	Source string
	// MaxTasks bounds tasks returned by superagent_status (1–128, default 64).
	MaxTasks int
	// MaxReports bounds reports returned per superagent_reports call (1–128, default 32).
	MaxReports int
	// MaxSubmitBytes bounds Trigger.Text for superagent_submit (1–65536, default 65536).
	MaxSubmitBytes int
}

type StatusInput struct {
	Limit int `json:"limit,omitempty" jsonschema:"Maximum number of task summaries to return."`
}

type StatusOutput struct {
	Tasks     []superagent.TaskStatus `json:"tasks"`
	Total     int                     `json:"total"`
	Truncated bool                    `json:"truncated"`
}

type ReportsInput struct {
	Cursor int `json:"cursor,omitempty" jsonschema:"Zero-based report count cursor."`
	Limit  int `json:"limit,omitempty" jsonschema:"Maximum number of public reports to return."`
}

type ReportsOutput struct {
	Reports    []superagent.Report `json:"reports"`
	NextCursor int                 `json:"next_cursor"`
	HasMore    bool                `json:"has_more"`
}

type SubmitInput struct {
	ID     string `json:"id" jsonschema:"Stable unique event ID within the server source."`
	Thread string `json:"thread" jsonschema:"Target conversation thread identifier."`
	Kind   string `json:"kind,omitempty" jsonschema:"Trigger kind: request (default) or signal."`
	Text   string `json:"text" jsonschema:"Untrusted trigger text."`
}

type SubmitOutput struct {
	Accepted  bool `json:"accepted"`
	Duplicate bool `json:"duplicate"`
}

// New constructs a configured *mcp.Server ready to run on stdio or Streamable HTTP.
func New(cfg Config) (*mcp.Server, error) {
	if cfg.Coordinator == nil {
		return nil, errors.New("mcpserver: require a Coordinator")
	}
	if strings.TrimSpace(cfg.Name) == "" {
		cfg.Name = "pi-go-superagent"
	}
	if strings.TrimSpace(cfg.Version) == "" {
		cfg.Version = "1.0.0"
	}
	if cfg.MaxTasks == 0 {
		cfg.MaxTasks = defaultMaxTasks
	}
	if cfg.MaxTasks < 1 || cfg.MaxTasks > maxAllowedLimit {
		return nil, fmt.Errorf("mcpserver: MaxTasks must be 1–%d", maxAllowedLimit)
	}
	if cfg.MaxReports == 0 {
		cfg.MaxReports = defaultMaxReports
	}
	if cfg.MaxReports < 1 || cfg.MaxReports > maxAllowedLimit {
		return nil, fmt.Errorf("mcpserver: MaxReports must be 1–%d", maxAllowedLimit)
	}
	if cfg.MaxSubmitBytes == 0 {
		cfg.MaxSubmitBytes = maxSubmitBytes
	}
	if cfg.MaxSubmitBytes < 1 || cfg.MaxSubmitBytes > maxSubmitBytes {
		return nil, fmt.Errorf("mcpserver: MaxSubmitBytes must be 1–%d", maxSubmitBytes)
	}
	if cfg.AllowSubmit {
		if strings.TrimSpace(cfg.Source) == "" || len(cfg.Source) > 256 || !utf8.ValidString(cfg.Source) || strings.ContainsRune(cfg.Source, 0) || cfg.Source == "superagent.background" {
			return nil, errors.New("mcpserver: AllowSubmit requires a valid non-reserved Source")
		}
	}

	readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true}
	srv := mcp.NewServer(&mcp.Implementation{Name: cfg.Name, Version: cfg.Version}, nil)

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "superagent_status",
		Description: "Read bounded public task status summaries from the SuperAgent coordinator.",
		Annotations: readOnly,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in StatusInput) (*mcp.CallToolResult, StatusOutput, error) {
		if err := checkAuth(ctx, cfg.Authorize, "superagent_status"); err != nil {
			return nil, StatusOutput{}, err
		}
		limit := cfg.MaxTasks
		if in.Limit > 0 && in.Limit < limit {
			limit = in.Limit
		}
		if in.Limit < 0 {
			return nil, StatusOutput{}, errors.New("mcpserver: limit must be nonnegative")
		}
		tasks := cfg.Coordinator.Status().Tasks
		total := len(tasks)
		truncated := total > limit
		if truncated {
			tasks = tasks[:limit]
		}
		if tasks == nil {
			tasks = []superagent.TaskStatus{}
		}
		return nil, StatusOutput{Tasks: tasks, Total: total, Truncated: truncated}, nil
	})

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "superagent_reports",
		Description: "Read bounded public reports from the SuperAgent coordinator starting at a count cursor.",
		Annotations: readOnly,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in ReportsInput) (*mcp.CallToolResult, ReportsOutput, error) {
		if err := checkAuth(ctx, cfg.Authorize, "superagent_reports"); err != nil {
			return nil, ReportsOutput{}, err
		}
		if in.Cursor < 0 || in.Limit < 0 {
			return nil, ReportsOutput{}, errors.New("mcpserver: cursor and limit must be nonnegative")
		}
		limit := cfg.MaxReports
		if in.Limit > 0 && in.Limit < limit {
			limit = in.Limit
		}
		all := cfg.Coordinator.ReportsSince(in.Cursor)
		hasMore := len(all) > limit
		if hasMore {
			all = all[:limit]
		}
		if all == nil {
			all = []superagent.Report{}
		}
		return nil, ReportsOutput{
			Reports:    all,
			NextCursor: in.Cursor + len(all),
			HasMore:    hasMore,
		}, nil
	})

	if cfg.AllowSubmit {
		mcp.AddTool(srv, &mcp.Tool{
			Name:        "superagent_submit",
			Description: "Submit one host-scoped trigger to the SuperAgent coordinator.",
		}, func(ctx context.Context, _ *mcp.CallToolRequest, in SubmitInput) (*mcp.CallToolResult, SubmitOutput, error) {
			if err := checkAuth(ctx, cfg.Authorize, "superagent_submit"); err != nil {
				return nil, SubmitOutput{}, err
			}
			kind := in.Kind
			if kind == "" {
				kind = "request"
			}
			if kind != "request" && kind != "signal" {
				return nil, SubmitOutput{}, fmt.Errorf("mcpserver: unsupported trigger kind %q", kind)
			}
			if strings.TrimSpace(in.Text) == "" || len(in.Text) > cfg.MaxSubmitBytes || !utf8.ValidString(in.Text) || strings.ContainsRune(in.Text, 0) {
				return nil, SubmitOutput{}, fmt.Errorf("mcpserver: text must be 1–%d valid UTF-8 bytes without NUL", cfg.MaxSubmitBytes)
			}
			accepted, err := cfg.Coordinator.Submit(superagent.Trigger{
				ID:     in.ID,
				Source: cfg.Source,
				Thread: in.Thread,
				Kind:   kind,
				Text:   in.Text,
			})
			if err != nil {
				return nil, SubmitOutput{}, err
			}
			return nil, SubmitOutput{Accepted: accepted, Duplicate: !accepted}, nil
		})
	}

	return srv, nil
}

func checkAuth(ctx context.Context, fn func(context.Context, string) error, tool string) (err error) {
	if fn == nil {
		return nil
	}
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("mcpserver: authorize panicked: %v", p)
		}
	}()
	return fn(ctx, tool)
}
