package app

import (
	"testing"

	"github.com/vishalshetagar/pact/internal/project"
	"github.com/vishalshetagar/pact/internal/repository"
)

func TestBundles(t *testing.T) {
	h := testHost(t)
	h.shareHistory = true
	startTest(t, h)
	w, e := h.poll("a")
	must(t, e)
	cache := repository.Repo{Dir: t.TempDir()}
	must(t, cache.ImportBundle(t.Context(), *w))
	b := []byte("package weather\n")
	must(t, h.submit("a", project.Result{ID: w.Task.ID, Token: w.Task.Token, Changes: project.Changes{"units.go": &b}}))
	must(t, h.presence("a", project.Presence{LastTip: w.Task.Input}))
	next, e := h.poll("a")
	must(t, e)
	if next == nil || next.BundleBase != w.Task.Input {
		t.Fatal("incremental bundle missing")
	}
	must(t, cache.ImportBundle(t.Context(), *next))
	tip, e := cache.Ref(t.Context(), "refs/heads/pact-snapshot")
	must(t, e)
	if tip != next.Task.Input {
		t.Fatal("wrong cache tip")
	}
}
