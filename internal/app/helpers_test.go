package app

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/vishalshetagar/pact/internal/demo"
	"github.com/vishalshetagar/pact/internal/storage"
)

func must(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}

func testHost(t *testing.T) *Host {
	t.Helper()
	dir := t.TempDir()
	repo, e := demo.Create(t.Context(), filepath.Join(dir, "weather app"))
	must(t, e)
	db, e := storage.Open(dir)
	must(t, e)
	t.Cleanup(func() { db.Close() })
	return &Host{cfg: Config{"Weather MCP", "plan.json"}, repo: repo, store: db, ctx: t.Context(), workers: map[string]time.Time{}}
}

func waitPlan(t *testing.T, h *Host) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for h.status().Run.State == "planning" && time.Now().Before(deadline) {
		time.Sleep(15 * time.Millisecond)
	}
	if r := h.status().Run; r.State != "running" {
		t.Fatalf("plan not running: %+v", r)
	}
}

func startTest(t *testing.T, h *Host) {
	t.Helper()
	_, e := h.start("Build")
	must(t, e)
	waitPlan(t, h)
}
