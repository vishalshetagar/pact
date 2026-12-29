package app

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/vishalshetagar/pact/internal/project"
)

// Bound simultaneous archive copies and optional Git bundle processes.
const maxPreparing = 4

func (h *Host) poll(who string) (*project.Work, error) {
	w, previous, err := h.reserveWork(who)
	if err != nil || w == nil {
		return nil, err
	}
	// Leave time for transport within the worker's 20-second RPC deadline.
	ctx, cancel := context.WithTimeout(h.ctx, 18*time.Second)
	defer cancel()
	err = h.prepareWork(ctx, w, previous)
	return h.finishWork(w, err)
}

// reserveWork persists a lease before releasing the host for other requests.
func (h *Host) reserveWork(who string) (*project.Work, string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.fatal != nil {
		return nil, "", h.fatal
	}
	now := time.Now()
	h.workers[who] = now
	if h.run.Expire(now) {
		if e := h.save(); e != nil {
			return nil, "", e
		}
	}
	if h.preparing >= maxPreparing {
		return nil, "", nil
	}
	if h.run.State != "running" {
		return nil, "", nil
	}
	t := h.run.Choose(who, now, h.run.WorkerFilter(who, now, h.workers, h.profiles))
	if t == nil {
		return nil, "", nil
	}
	history, err := h.briefing(who, t.ID)
	if err == nil {
		t.Revision, err = h.contractRevision()
	}
	if err != nil {
		h.block(err)
		return nil, "", err
	}
	w := &project.Work{Collaboration: true, RequiredChecks: h.run.RequiredChecks, RunID: h.run.ID, History: history, Task: *t, Objective: h.run.Objective, Plan: h.plan}
	for _, s := range h.run.Tasks {
		if s.State == "done" && slices.Contains(t.Needs, s.ID) {
			w.Context = append(w.Context, s.ID+": "+s.Summary)
		}
	}
	if err := h.save(); err != nil {
		return nil, "", err
	}

	h.preparing++
	return w, h.profiles[who].LastTip, nil
}

// finishWork discards stale work if the owner paused, disconnected or was
// revoked while Git was preparing the files.
func (h *Host) finishWork(w *project.Work, err error) (*project.Work, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.preparing--
	t := h.match(w.Task.Owner, w.Task.ID, w.Task.Token)
	if t == nil || h.run.ID != w.RunID {
		return nil, nil
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return nil, h.requeue(t, "timed out preparing assignment")
	}
	if err != nil {
		h.block(err)
		return nil, err
	}
	t.Until = time.Now().Add(project.LeaseTTL)
	w.Task.Until = t.Until
	return w, nil
}

func (h *Host) match(who, key, token string) *project.Task {
	t := h.run.Task(key)
	if h.fatal != nil || h.run.State != "running" || t == nil || t.State != "running" || t.Token != token || t.Owner != who || !time.Now().Before(t.Until) {
		return nil
	}
	return t
}

func (h *Host) depart(worker string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.workers, worker)
	delete(h.profiles, worker)
	for i := range h.run.Tasks {
		if h.run.Tasks[i].Owner == worker && h.run.Tasks[i].State == "running" {
			h.run.Tasks[i].Until = time.Time{}
		}
	}
	if h.run.Expire(time.Now()) {
		h.save()
	}
}

func (h *Host) beat(who, key, token string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	t := h.match(who, key, token)
	if t == nil {
		return errors.New("assignment no longer active")
	}
	h.workers[who] = time.Now()
	t.Until = time.Now().Add(project.LeaseTTL)
	return nil
}

func (h *Host) presence(who string, p project.Presence) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	switch p.Capacity {
	case "unknown", "available", "constrained", "exhausted", "":
	default:
		return errors.New("invalid capacity")
	}
	if len(p.Tools) > 64 || len(p.LastTip) > 64 {
		return errors.New("invalid worker capabilities")
	}
	for _, s := range p.Tools {
		if len(s) > 64 || !project.SafePath(s) {
			return errors.New("invalid tool name")
		}
	}
	if h.profiles == nil {
		h.profiles = map[string]project.Presence{}
	}
	h.profiles[who] = p
	h.workers[who] = time.Now()
	if p.Paused || p.Capacity == "exhausted" {
		for i := range h.run.Tasks {
			t := &h.run.Tasks[i]
			if t.State == "running" && t.Owner == who {
				return h.requeue(t, "worker paused or at usage limit")
			}
		}
	}
	return nil
}

func (h *Host) requeue(t *project.Task, reason string) error {
	t.Token = ""
	t.Retry = project.CleanText(reason)
	t.State = "pending"
	t.Owner = ""
	h.run.Log("%s requeued: %s", t.ID, t.Retry)
	if t.Attempt-t.RetryBase >= 3 {
		t.State = "failed"
		h.run.SettleFailures()
	}
	return h.save()
}
