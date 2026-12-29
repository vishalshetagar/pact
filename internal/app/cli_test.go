package app

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/vishalshetagar/pact/internal/demo"
	"github.com/vishalshetagar/pact/internal/storage"
)

func TestHostLifecycle(t *testing.T) {
	dir := t.TempDir()
	repo, e := demo.Create(t.Context(), filepath.Join(dir, "repo"))
	must(t, e)
	t.Chdir(repo.Dir)
	t.Setenv("PACT_HOME", filepath.Join(dir, "data"))
	_, state, e := projectRoot(t.Context())
	must(t, e)
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	command := func(args ...string) error { cmd := Command(); cmd.SetArgs(args); return cmd.ExecuteContext(ctx) }
	for _, verb := range []string{"create", "host"} {
		exited := make(chan error, 1)
		args := []string{verb, "Weather MCP", "--no-worker", "--lan", "off"}
		if verb == "create" {
			args = append(args, "--plan", "plan.json")
		}
		go func() { exited <- command(args...) }()
		store, err := storage.Open(state)
		must(t, err)
		var ep endpoint
		for store.Get("endpoint", &ep) != nil {
			select {
			case e := <-exited:
				t.Fatalf("early exit: %v", e)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case <-time.After(25 * time.Millisecond):
			}
		}
		must(t, command("status", "--json"))
		if verb == "create" {
			must(t, command("run", "Implement"))
			for {
				r, e := store.Latest()
				must(t, e)
				if r.State != "planning" {
					if r.State != "running" {
						t.Fatal(r)
					}
					break
				}
				select {
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				case <-time.After(20 * time.Millisecond):
				}
			}
		} else {
			r, e := store.Latest()
			must(t, e)
			if r.State != "running" || r.Objective != "Implement" {
				t.Fatal("lost saved run")
			}
			must(t, command("message", "Confirm changes", "--to", "units"))
			must(t, command("inbox", "--after", "0"))
			must(t, command("usage"))
			must(t, command("activity"))
			if command("retry") == nil || command("reassign", "units", "--to", "missing") == nil {
				t.Fatal("invalid control accepted")
			}
			must(t, command("cancel", r.ID))
		}
		must(t, command("stop"))
		must(t, <-exited)
		must(t, command("status", "--json"))
		must(t, store.Close())
	}
}
