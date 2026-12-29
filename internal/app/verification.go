package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"

	"github.com/vishalshetagar/pact/internal/agent/codex"
	"github.com/vishalshetagar/pact/internal/project"
	"github.com/vishalshetagar/pact/internal/repository"
)

type verifier func(context.Context, repository.Repo, string, [][]string) ([]project.Evidence, error)

func checkSuite(ctx context.Context, r repository.Repo, tip string, checks [][]string) ([]project.Evidence, error) {
	if len(checks) == 0 {
		return nil, errors.New("no required checks configured, supply --check at host startup")
	}
	snap, e := r.Snapshot(ctx, tip)
	if e != nil {
		return nil, e
	}
	var report []project.Evidence
	for _, cmd := range checks {
		d, e := repository.Checkout(snap)
		if e != nil {
			return report, e
		}
		ev, e := codex.CheckCommand(ctx, d, cmd)
		os.RemoveAll(d)
		ev.Commit = tip
		report = append(report, ev)
		if e != nil {
			return report, e
		}
	}
	return report, nil
}

func (h *Host) beginChecks() error {
	if err := h.checkPolicy(); err != nil {
		return h.block(err)
	}
	h.run.State = "checking"
	h.run.Log("checking assembled commit %s", h.run.Tip)
	if e := h.save(); e != nil {
		return e
	}
	ctx, cancel := context.WithCancel(h.ctx)
	h.cancel = cancel
	tip, key, branch := h.run.Tip, h.run.ID, h.run.Branch
	go func() {
		defer cancel()
		evidence, e := h.verify(ctx, h.repo, tip, h.checks)
		h.mu.Lock()
		defer h.mu.Unlock()
		if ctx.Err() != nil || h.run.State != "checking" || h.run.ID != key {
			return
		}
		h.run.Evidence = append(h.run.Evidence, evidence...)
		actual, err := h.repo.Ref(ctx, "refs/heads/"+branch)
		if err != nil || actual != tip {
			h.block(errors.New("integration tip changed during verification"))
			return
		}
		if e == nil {
			if len(evidence) == 0 || len(evidence) != len(h.checks) {
				h.block(errors.New("missing test evidence"))
				return
			}
			for i, v := range evidence {
				if v.Commit != tip || v.Exit != 0 || !slices.Equal(v.Command, h.checks[i]) {
					h.block(errors.New("invalid test evidence"))
					return
				}
			}
			h.run.State = "review"
			h.run.Detail = "All required checks passed. Review the integration branch before publishing."
			h.run.Log("verified %s", tip)
			h.save()
			return
		}
		if h.run.Repairs >= 2 || len(evidence) == 0 || evidence[len(evidence)-1].Exit < 0 {
			h.block(e)
			return
		}
		var paths []string
		for _, t := range h.run.Tasks {
			for _, p := range t.Paths {
				if !slices.Contains(paths, p) {
					paths = append(paths, p)
				}
			}
		}
		if len(paths) == 0 {
			h.block(e)
			return
		}
		h.run.Repairs++
		taskID := fmt.Sprintf("repair-%d-%s", h.run.Repairs, project.NewID()[:6])
		h.run.Tasks = append(h.run.Tasks, project.Task{Spec: project.Spec{ID: taskID, Paths: paths, Goal: "Repair the integrated implementation without weakening tests. " + e.Error() + "\n" + evidence[len(evidence)-1].Output}, State: "pending"})
		h.run.State = "running"
		h.run.Log("scheduled %s because %s", taskID, e)
		h.save()
	}()
	return nil
}
