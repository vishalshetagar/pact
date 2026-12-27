package app

import (
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"

	"github.com/vishalshetagar/pact/internal/mcpbridge"
	"github.com/vishalshetagar/pact/internal/storage"
)

func leadMCP(c *cobra.Command, _ []string) error {
	name, _ := c.Flags().GetString("workstation")
	dir, e := location(c.Context(), name, "mcp")
	if e != nil {
		return e
	}
	store, e := storage.Open(dir)
	if e != nil {
		return e
	}
	defer store.Close()
	var ep endpoint
	if e = store.Get("endpoint", &ep); e != nil {
		return errors.New("start pact host in this repository first")
	}
	cli, e := newClient(c.Context(), ep)
	if e != nil {
		return e
	}
	return mcpbridge.New(cli.call).Run(c.Context(), &mcp.StdioTransport{})
}
