package app

import (
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/vishalshetagar/pact/internal/mcpbridge"
	"github.com/vishalshetagar/pact/internal/pairing"
	"github.com/vishalshetagar/pact/internal/project"
)

func TestLeadMCP(t *testing.T) {
	h := testHost(t)
	s := &server{host: h, admin: project.NewID()}
	cert, e := pairing.MakeIdentity()
	must(t, e)
	listener, addr, e := s.listen("ipc", cert, true)
	must(t, e)
	defer listener.Close()
	c, e := newClient(t.Context(), endpoint{addr, s.admin, cert.Certificate[0]})
	must(t, e)
	m := mcpbridge.New(c.call)
	x, y := mcp.NewInMemoryTransports()
	ss, e := m.Connect(t.Context(), x, nil)
	must(t, e)
	defer ss.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	session, e := client.Connect(t.Context(), y, nil)
	must(t, e)
	defer session.Close()
	list, e := session.ListTools(t.Context(), nil)
	must(t, e)
	if len(list.Tools) != 7 {
		t.Fatal("incorrect MCP scope")
	}
	for _, tool := range []string{"start_run", "start_run", "get_run_status", "list_blockers", "send_message", "read_messages", "get_usage", "get_activity"} {
		input := map[string]any{}
		if tool == "start_run" {
			input = map[string]any{"objective": "implement", "request_id": "demo"}
		}
		if tool == "send_message" {
			input = map[string]any{"text": "contract ready"}
		}
		reply, e := session.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: input})
		must(t, e)
		if reply.IsError {
			t.Fatalf("%s: %v", tool, reply.Content)
		}
	}
	waitPlan(t, h)
}
