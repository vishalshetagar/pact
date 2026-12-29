package app

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/vishalshetagar/pact/internal/project"
	"github.com/vishalshetagar/pact/internal/repository"
)

func (h *Host) failTask(t *project.Task, reason string) error {
	t.State = "failed"
	t.Retry = project.CleanText(reason)
	t.Token = ""
	h.run.Log("%s failed on %s: %s", t.ID, t.Owner, t.Retry)
	h.run.SettleFailures()
	return h.save()
}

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
		if v.MissingTool != "" && !slices.Contains(h.profiles[who].Tools, v.MissingTool) {
			for _, cmd := range h.run.RequiredChecks {
				if len(cmd) > 0 && cmd[0] == v.MissingTool && !slices.Contains(t.Tools, v.MissingTool) {
					t.Tools = append(slices.Clone(t.Tools), v.MissingTool)
					return h.requeue(t, "local tool unavailable, resume checkpoint on a device with "+v.MissingTool)
				}
			}
		}
		if v.Transient {
			return h.requeue(t, v.Problem)
		}
		return h.failTask(t, v.Problem)
	}
	revision, err := h.contractRevision()
	if err != nil {
		return err
	}
	if t.Revision < revision {
		return h.requeue(t, "project interface changed, review new contracts")
	}
	var credit string
	if err := h.store.Get("credit/"+who, &credit); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	runID, tip, task := h.run.ID, h.run.Tip, *t
	h.mu.Unlock()
	commit, e := h.repo.Integrate(h.ctx, runID, tip, &task, v.Changes, credit)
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
		if errors.Is(e, repository.ErrNoChanges) {
			return h.failTask(t, e.Error())
		}
		if strings.Contains(e.Error(), "conflicting edit") {
			return h.requeue(t, e.Error())
		}
		t.State = "failed"
		t.Retry = project.CleanText(e.Error())
		t.Token = ""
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
	h.run.SettleFailures()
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
