package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/vishalshetagar/pact/internal/project"
	"github.com/vishalshetagar/pact/internal/repository"
)

func TestVerifyAndRepair(t *testing.T) {
	h := testHost(t)
	h.checks = [][]string{{"go", "test"}}
	attempts := 0
	h.verify = func(ctx context.Context, r repository.Repo, tip string, c [][]string) ([]project.Evidence, error) {
		attempts++
		ev := project.Evidence{Command: c[0], Commit: tip}
		if attempts == 1 {
			ev.Exit = 1
			return []project.Evidence{ev}, errors.New("failure")
		}
		return []project.Evidence{ev}, nil
	}
	startTest(t, h)
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		r := h.status().Run
		if r.State == "review" {
			if len(r.Evidence) != 2 || r.Evidence[1].Commit != r.Tip || r.Repairs != 1 {
				t.Fatal("invalid evidence")
			}
			return
		}
		if r.State == "blocked" {
			t.Fatal(r.Detail)
		}
		w, e := h.poll("a")
		must(t, e)
		if w == nil {
			time.Sleep(10 * time.Millisecond)
			continue
		}
		res := project.Result{ID: w.Task.ID, Token: w.Task.Token, Summary: "fixture test evidence"}
		if len(w.Task.Paths) > 0 {
			b := []byte("package weather\n//" + w.Task.ID)
			res.Changes = project.Changes{w.Task.Paths[0]: &b}
		}
		must(t, h.submit("a", res))
	}
	t.Fatal("verification did not finish")
}
