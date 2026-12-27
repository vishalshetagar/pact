package codex

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vishalshetagar/pact/internal/demo"
	"github.com/vishalshetagar/pact/internal/project"
)

func TestLiveSandbox(t *testing.T) {
	if os.Getenv("PACT_TEST_CODEX") != "1" {
		t.Skip("opt-in installed CLI protocol test, no model turn")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	dir := filepath.Join(t.TempDir(), "weather app")
	_, err := demo.Create(ctx, dir)
	must(t, err)
	a, e := openApp(ctx, dir)
	must(t, e)
	var reply struct {
		Thread  struct{ ID string }
		Sandbox struct{ Type string }
	}
	rt := &runtimeTask{ctx: ctx, dir: dir, work: &project.Work{}}
	must(t, a.call("thread/start", threadOptions(rt), &reply))
	if reply.Thread.ID == "" || reply.Sandbox.Type != "readOnly" {
		t.Fatal("isolation unavailable")
	}
	var l limits
	must(t, a.call("account/rateLimits/read", fields{}, &l))
	a.close()
	if l.capacity() == "" {
		t.Fatal("capacity detection")
	}
	must(t, os.WriteFile(filepath.Join(dir, "weather.go"), []byte("package weather\nfunc fahrenheit(c int)int{return 32+c*9/5}\nfunc validLat(n int)bool{return n<=90&&n>=-90}\n"), 0600))
	ev, e := CheckCommand(ctx, dir, []string{"go", "test", "-count=1", "./..."})
	if e != nil {
		t.Fatalf("sandbox: %v / %s", e, ev.Output)
	}
}
