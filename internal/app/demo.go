package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/vishalshetagar/pact/internal/demo"
	"github.com/vishalshetagar/pact/internal/project"
	"github.com/vishalshetagar/pact/internal/repository"
	"github.com/vishalshetagar/pact/internal/storage"
	"github.com/vishalshetagar/pact/internal/tui"
)

func runDemo(ctx context.Context) error {
	dir, e := os.MkdirTemp("", "pact-demo-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(dir)
	r, e := demo.Create(ctx, filepath.Join(dir, "weather"))
	if e != nil {
		return e
	}
	store, e := storage.Open(dir)
	if e != nil {
		return e
	}
	defer store.Close()
	h := &Host{ctx: ctx, repo: r, store: store, cfg: Config{Name: "Weather MCP", Plan: "plan.json"}, workers: map[string]time.Time{}}
	fmt.Println("Offline demo · two simulated workers · disposable Git repository")
	if _, e = h.start("Implement both weather functions and verify them together"); e != nil {
		return e
	}
	for h.status().Run.State == "planning" {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
	a, e := h.poll("laptop-a")
	if e != nil {
		return e
	}
	b, e := h.poll("laptop-b")
	if e != nil {
		return e
	}
	if a == nil || b == nil {
		return fmt.Errorf("could not assign tasks: %s", h.status().Run.Detail)
	}
	tui.Show(h.status())
	for _, v := range []struct {
		w         *project.Work
		name, src string
	}{
		{a, "units.go", "package weather\nfunc fahrenheit(c int) int { return c*9/5+32 }\n"},
		{b, "range.go", "package weather\nfunc validLat(n int) bool { return n >= -90 && n <= 90 }\n"},
	} {
		data := []byte(v.src)
		if e = h.submit(v.w.Task.Owner, project.Result{ID: v.w.Task.ID, Token: v.w.Task.Token, Changes: project.Changes{v.name: &data}, Summary: "Implemented " + v.name}); e != nil {
			return e
		}
	}
	test, e := h.poll("laptop-a")
	if e != nil {
		return e
	}
	if test == nil {
		return errors.New("verification not scheduled: " + h.status().Run.Detail)
	}
	d, e := repository.Checkout(test.Files)
	if e != nil {
		return e
	}
	defer os.RemoveAll(d)
	cmd := exec.CommandContext(ctx, "go", "test", "-count=1", "./...")
	cmd.Dir = d
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOPROXY=off", "GOTOOLCHAIN=local")
	out, e := cmd.CombinedOutput()
	if e != nil {
		return fmt.Errorf("combined test: %w: %s", e, out)
	}
	if e = h.submit(test.Task.Owner, project.Result{ID: test.Task.ID, Token: test.Task.Token, Summary: string(out)}); e != nil {
		return e
	}
	fmt.Print(string(out))
	tui.Show(h.status())
	head, e := r.Base(ctx)
	if e != nil || head != h.status().Run.Base {
		return errors.New("original checkout changed")
	}
	fmt.Println("PASS · both contributions tested together, original checkout unchanged. Demo files will be removed.")
	return nil
}
