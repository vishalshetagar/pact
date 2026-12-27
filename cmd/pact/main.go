package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"

	"github.com/vishalshetagar/pact/internal/app"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	if err := app.Command().ExecuteContext(ctx); err != nil && ctx.Err() == nil {
		fmt.Fprintln(os.Stderr, "pact:", err)
		os.Exit(1)
	}
}
