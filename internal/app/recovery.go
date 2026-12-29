package app

import (
	"errors"
	"fmt"
	"net/mail"
	"slices"
	"strings"
	"time"

	"github.com/vishalshetagar/pact/internal/project"
)

func (h *Host) checkPolicy() error {
	if len(h.run.RequiredChecks) > 0 && (h.verify == nil || !slices.EqualFunc(h.run.RequiredChecks, h.checks, slices.Equal[[]string])) {
		return errors.New("required checks changed, reopen the host with the original checks")
	}
	return nil
}

// resumeRun never edits refs or accepts an unverified patch. Old attempts keep
// their generation for audit and only a fresh lease can submit new work.
func (h *Host) resumeRun(op, id, target string) error {
	h.integrateMu.Lock()
	defer h.integrateMu.Unlock()
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.fatal != nil {
		return h.fatal
	}
	r := &h.run
	if (r.State != "blocked" && r.State != "running") || len(r.Tasks) == 0 {
		return errors.New("need a blocked or running run with a saved plan")
	}
	if err := h.checkPolicy(); err != nil {
		return err
	}
	tip, err := h.repo.Ref(h.ctx, "refs/heads/"+r.Branch)
	if err != nil || tip != r.Tip {
		return errors.New("integration branch changed, inspect it before recovery")
	}
	snap, err := h.repo.Snapshot(h.ctx, r.Base)
	if err != nil {
		return err
	}
	plan, err := h.document(snap)
	if err != nil || r.PlanDigest != "" && digest([]byte(plan)) != r.PlanDigest {
		return errors.New("cannot restore pinned plan")
	}
	if op == "reassign" {
		t := r.Task(id)
		if t == nil || t.State == "done" || t.State == "cancelled" {
			return errors.New("select an unfinished task")
		}
		candidate := *t
		candidate.Target = ""
		if target == "" || time.Since(h.workers[target]) >= project.LeaseTTL || !project.CanWork(target, h.profiles[target], &candidate) {
			return errors.New("target must be connected, available and have all required tools")
		}
		if t.State == "running" && t.Owner == target {
			return errors.New("already assigned to that device")
		}
	}
	changed, complete := false, true
	for i := range r.Tasks {
		t := &r.Tasks[i]
		if t.State == "done" {
			continue
		}
		complete = false
		if op == "reassign" && id != t.ID || op != "reassign" && t.State != "failed" && t.State != "interrupted" {
			continue
		}
		t.State = "pending"
		t.Token, t.Owner, t.Progress = "", "", ""
		t.Until = time.Time{}
		t.Target = target
		t.RetryBase = t.Attempt
		changed = true
		r.Log("%s queued by lead (%s %s)", t.ID, op, target)
	}
	if !changed && !(op == "recover" && r.State == "blocked") {
		return errors.New("no matching tasks to retry")
	}
	h.plan = plan
	r.Detail = ""
	r.State = "running"
	if complete {
		if h.verify != nil {
			return h.beginChecks()
		}
		r.State = "review"
	}
	r.SettleFailures()
	return h.save()
}

// Only the local lead may associate a device with a Git trailer.
func (h *Host) credit(device, identity string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if device == "" || len(device) > 80 || !project.SafePath(device) || strings.Contains(device, "/") {
		return errors.New("invalid device")
	}
	if identity == "-" {
		return h.store.Put("credit/"+device, "")
	}
	if _, ok := h.workers[device]; !ok {
		return errors.New("unknown device, use pact agents")
	}
	a, err := mail.ParseAddress(identity)
	if err != nil || len(identity) > 240 || a.Name == "" || strings.ContainsAny(a.Name, "<>") || project.CleanText(identity) != identity || identity != fmt.Sprintf("%s <%s>", a.Name, a.Address) {
		return errors.New("expected Name <email> or - to clear")
	}
	return h.store.Put("credit/"+device, identity)
}
