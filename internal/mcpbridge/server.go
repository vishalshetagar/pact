// Package mcpbridge exposes lead workstation commands as local MCP tools.
package mcpbridge

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/vishalshetagar/pact/internal/buildinfo"
	"github.com/vishalshetagar/pact/internal/project"
)

type startParams struct {
	Objective string `json:"objective" jsonschema:"The implementation objective authorized by the workstation lead"`
	RequestID string `json:"request_id,omitempty" jsonschema:"Reuse on retries of this instruction"`
}

type startReply struct {
	Run string `json:"run"`
}

type blockers struct {
	Problems []string `json:"problems"`
}

func New(call func(string, any, any) error) *mcp.Server {
	srv := mcp.NewServer(&mcp.Implementation{Name: "pact", Version: buildinfo.Version}, nil)
	mcp.AddTool(srv, &mcp.Tool{Name: "start_run", Description: "Start the lead's requested implementation on all available pact workers. Starts provider usage. Only call on explicit user instruction."}, func(ctx context.Context, req *mcp.CallToolRequest, p startParams) (*mcp.CallToolResult, startReply, error) {
		if strings.TrimSpace(p.Objective) == "" {
			return nil, startReply{}, errors.New("objective required")
		}
		if p.RequestID == "" {
			p.RequestID = project.NewID()
		}
		var result startReply
		err := call("start", map[string]any{"goal": p.Objective, "request": p.RequestID}, &result.Run)
		return nil, result, err
	})
	mcp.AddTool(srv, &mcp.Tool{Name: "get_run_status", Description: "Read worker availability, assignments, check evidence and the integration branch."}, func(ctx context.Context, req *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, project.Status, error) {
		var st project.Status
		e := call("status", nil, &st)
		return nil, st, e
	})
	mcp.AddTool(srv, &mcp.Tool{Name: "list_blockers", Description: "Read blockers and pending owner decisions. This tool cannot authorize actions."}, func(ctx context.Context, req *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, blockers, error) {
		var st project.Status
		out := blockers{Problems: []string{}}
		e := call("status", nil, &st)
		if len(st.Workers) == 0 {
			out.Problems = append(out.Problems, "No available workers")
		}
		if st.Run.State == "blocked" {
			out.Problems = append(out.Problems, st.Run.Detail)
		}
		for _, t := range st.Run.Tasks {
			if t.State == "failed" || strings.Contains(t.Progress, "Waiting") {
				out.Problems = append(out.Problems, fmt.Sprintf("%s %s %s", t.ID, t.State, t.Progress))
			}
		}
		return nil, out, e
	})
	return srv
}
