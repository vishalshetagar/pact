package app

import (
	"errors"
	"fmt"
	"time"
)

func (h *Host) save() error {
	if h.fatal != nil {
		return h.fatal
	}
	h.run.Observe(time.Now())
	if e := h.store.SaveRun(&h.run); e != nil {
		h.fatal = fmt.Errorf("cannot persist run, stop and reconcile: %w", e)
		if h.cancel != nil {
			h.cancel()
		}
	}
	return h.fatal
}

func (h *Host) restore() error {
	r, e := h.store.Latest()
	if e != nil {
		return e
	}
	h.run = r
	// Do not attribute downtime between the last save and restart to workers.
	h.run.Timing.Leases = 0
	if !r.Active() {
		return nil
	}

	if r.State != "running" && r.State != "checking" {
		return h.block(errors.New("interrupted during planning or checking, start a fresh run"))
	}
	tip, e := h.repo.Ref(h.ctx, "refs/heads/"+r.Branch)
	if e != nil || tip != r.Tip && !h.reconcile(tip) {
		return h.block(errors.New("integration branch changed while offline, inspect it before starting a new run"))
	}
	snap, e := h.repo.Snapshot(h.ctx, r.Base)
	if e != nil {
		return h.block(e)
	}
	h.plan, e = h.document(snap)
	if e != nil || r.PlanDigest != "" && digest([]byte(h.plan)) != r.PlanDigest {
		return h.block(errors.New("pinned plans no longer available"))
	}
	for i := range h.run.Tasks {
		t := &h.run.Tasks[i]
		if t.State == "running" {
			t.Token = ""
			t.Owner = ""
			t.State = "pending"
		}
	}
	complete := true
	h.run.SettleFailures()
	for _, t := range h.run.Tasks {
		if t.State != "done" {
			complete = false
		}
	}
	if complete {
		if h.verify != nil {
			return h.beginChecks()
		}
		h.run.State = "review"
	}
	h.run.Log("reopened from %s, invalidated old leases", tip)
	return h.save()
}

type journal struct{ Run, Task, Token, Base, Next, Summary string }

func (h *Host) reconcile(tip string) bool {
	var j journal
	if h.store.Get("integrating", &j) != nil || j.Run != h.run.ID || j.Base != h.run.Tip || j.Next != tip {
		return false
	}
	t := h.run.Task(j.Task)
	if t == nil || t.Token != j.Token || t.State != "running" {
		return false
	}
	h.run.Tip = tip
	t.State = "done"
	t.Commit = tip
	t.Summary = j.Summary
	h.run.Log("recovered integrated attempt %s at %s", j.Task, tip)
	return true
}
