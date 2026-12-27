package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"

	"github.com/vishalshetagar/pact/internal/app"
	"github.com/vishalshetagar/pact/internal/distribution"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	cmd := app.Command()
	if len(os.Args) == 1 && distribution.IsSetup() {
		cmd.SetArgs([]string{"install"})
	}
	if err := cmd.ExecuteContext(ctx); err != nil && ctx.Err() == nil {
		fmt.Fprintln(os.Stderr, "pact:", err)
		os.Exit(1)
	}
}
