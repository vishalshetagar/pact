package app

import (
	"strings"
	"testing"
	"time"

	"github.com/vishalshetagar/pact/internal/project"
)

func TestRecoveryAndCancel(t *testing.T) {
	h := testHost(t)
	startTest(t, h)
	first, e := h.poll("a")
	must(t, e)
	fresh := &Host{store: h.store, repo: h.repo, ctx: t.Context(), cfg: h.cfg, workers: map[string]time.Time{}}
	must(t, fresh.restore())
	w, e := fresh.poll("a")
	must(t, e)
	if w.Task.Attempt != 2 || w.Task.Token == first.Task.Token {
		t.Fatal("old lease survived")
	}
	if fresh.submit("a", project.Result{ID: first.Task.ID, Token: first.Task.Token}) == nil {
		t.Fatal("stale result accepted")
	}
	must(t, fresh.cancelRun(fresh.status().Run.ID))
	if fresh.beat("a", w.Task.ID, w.Task.Token) == nil {
		t.Fatal("cancelled turn still valid")
	}
}

func TestOutOfScopeResult(t *testing.T) {
	h := testHost(t)
	startTest(t, h)
	w, e := h.poll("a")
	must(t, e)
	x := []byte("unrelated")
	must(t, h.submit("a", project.Result{ID: w.Task.ID, Token: w.Task.Token, Changes: project.Changes{"plan.json": &x}}))
	r := h.status().Run
	if r.State != "blocked" || r.Base != r.Tip || !strings.Contains(r.Detail, "unclaimed") {
		t.Fatal(r)
	}
}
