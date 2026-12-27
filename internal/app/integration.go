package app

import (
	"errors"
	"fmt"
	"strings"

	"github.com/vishalshetagar/pact/internal/project"
)

func (h *Host) submit(who string, v project.Result) error {
	// Only one integration can advance the branch. Other host operations
	// remain available while Git builds the candidate in a private index.
	h.integrateMu.Lock()
	defer h.integrateMu.Unlock()
	h.mu.Lock()
	defer h.mu.Unlock()
	t := h.match(who, v.ID, v.Token)
	if t == nil {
		if old := h.run.Task(v.ID); old != nil && old.State == "done" && old.Token == v.Token && old.Owner == who {
			return nil
		}
		return errors.New("expired or invalid assignment")
	}
	if h.verify != nil && v.Problem == "" && strings.TrimSpace(v.Summary) == "" {
		return h.requeue(t, "missing implementation or verification summary")
	}
	if len(v.Summary) > 8192 || len(v.Problem) > 4096 {
		return errors.New("result message too long")
	}
	if v.Problem != "" {
		if v.Transient {
			return h.requeue(t, v.Problem)
		}
		t.State = "failed"
		return h.block(fmt.Errorf("%s on %s: %s", t.ID, who, v.Problem))
	}
	revision, err := h.contractRevision()
	if err != nil {
		return err
	}
	if t.Revision < revision {
		return h.requeue(t, "project interface changed, review new contracts")
	}
	runID, tip, task := h.run.ID, h.run.Tip, *t
	h.mu.Unlock()
	commit, e := h.repo.Integrate(h.ctx, runID, tip, &task, v.Changes)
	h.mu.Lock()
	t = h.match(who, v.ID, v.Token)
	if t == nil || h.run.ID != runID || h.run.Tip != tip {
		return errors.New("assignment changed during integration")
	}
	revision, err = h.contractRevision()
	if err != nil {
		return err
	}
	if t.Revision < revision {
		return h.requeue(t, "project interface changed, review new contracts")
	}
	if e != nil {
		if strings.Contains(e.Error(), "conflicting edit") {
			return h.requeue(t, e.Error())
		}
		t.State = "failed"
		return h.block(fmt.Errorf("integrating %s: %w", t.ID, e))
	}
	if commit != h.run.Tip {
		if e = h.store.Put("integrating", journal{h.run.ID, t.ID, t.Token, h.run.Tip, commit, v.Summary}); e != nil {
			return e
		}
		if _, e = h.repo.Git(h.ctx, "", nil, "update-ref", "refs/heads/"+h.run.Branch, commit, h.run.Tip); e != nil {
			return h.block(e)
		}
	}
	h.run.Tip = commit
	t.State = "done"
	t.Commit = commit
	t.Summary = v.Summary
	t.Progress = ""
	h.run.Log("%s completed by %s at %.10s", t.ID, who, commit)
	_, e = h.store.Exec("INSERT OR IGNORE INTO history(run,task,author,kind,recipient,body,msgid) VALUES(?,?,?,?,?,?,?)", h.run.ID, t.ID, who, "handoff", "", project.CleanText(v.Summary), h.run.ID+"/handoff/"+t.ID)
	if e != nil {
		return h.block(e)
	}
	for _, other := range h.run.Tasks {
		if other.State != "done" {
			return h.save()
		}
	}
	if h.verify != nil {
		return h.beginChecks()
	}
	h.run.State = "review"
	h.run.Detail = "Integrated locally. Review and run project checks before merging."
	h.run.Log("review %s", h.run.Branch)
	return h.save()
}
