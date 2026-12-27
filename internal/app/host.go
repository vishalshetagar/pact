package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/vishalshetagar/pact/internal/project"
	"github.com/vishalshetagar/pact/internal/repository"
	"github.com/vishalshetagar/pact/internal/storage"
)

type Config struct {
	Name, Plan string
}

type planner interface {
	Plan(context.Context, project.Snapshot, string, string, int) (project.Plan, error)
}

type Host struct {
	// Lock order is integrateMu then mu. File preparation never holds mu.
	integrateMu  sync.Mutex
	archives     repository.SnapshotCache
	mu           sync.Mutex
	preparing    int
	profiles     map[string]project.Presence
	plans        []string
	local        map[string]string
	checks       [][]string
	verify       verifier
	shareHistory bool

	cfg     Config
	store   *storage.Store
	repo    repository.Repo
	run     project.Run
	plan    string
	workers map[string]time.Time
	agent   planner
	cancel  context.CancelFunc
	ctx     context.Context
	fatal   error
}

func (h *Host) status() project.Status {
	h.mu.Lock()
	defer h.mu.Unlock()
	st := project.Status{Name: h.cfg.Name, Run: h.run}
	st.Run.Tasks = append([]project.Task(nil), h.run.Tasks...)
	st.Run.Evidence = append([]project.Evidence(nil), h.run.Evidence...)
	st.Run.Events = append([]string(nil), h.run.Events...)
	for i := range st.Run.Tasks {
		st.Run.Tasks[i].Token = ""
	}
	for k, last := range h.workers {
		if time.Since(last) < project.LeaseTTL {
			st.Workers = append(st.Workers, project.Worker{Name: k, Seen: last, Presence: h.profiles[k]})
		}
	}
	return st
}

func (h *Host) block(e error) error {
	h.run.State = "blocked"
	for i := range h.run.Tasks {
		t := &h.run.Tasks[i]
		if t.State == "running" {
			t.State = "interrupted"
			t.Token = ""
		}
	}
	h.run.Detail = e.Error()
	h.run.Log("blocked: %s", e)
	return h.save()
}

func (h *Host) start(goal string) (string, error) { return h.request(goal, project.NewID()) }

func (h *Host) request(goal, request string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.fatal != nil {
		return "", h.fatal
	}
	if request == "" || len(request) > 128 {
		return "", errors.New("invalid request ID")
	}
	var prior string
	err := h.store.QueryRow("SELECT run FROM requests WHERE id=?", request).Scan(&prior)
	if err == nil {
		return prior, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("look up run request: %w", err)
	}
	if h.verify != nil && len(h.checks) == 0 {
		return "", errors.New("no check configured, reopen with pact host NAME --check COMMAND")
	}
	if h.run.Active() {
		return "", fmt.Errorf("run %s already active", h.run.ID)
	}
	if strings.TrimSpace(goal) == "" || len(goal) > 8192 {
		return "", errors.New("supply a non-empty objective up to 8192 bytes")
	}
	base, e := h.repo.Base(h.ctx)
	if e != nil {
		return "", e
	}
	snap, e := h.repo.Snapshot(h.ctx, base)
	if e != nil {
		return "", e
	}
	text, e := h.document(snap)
	if e != nil {
		return "", e
	}
	doc := []byte(text)
	h.plan = text
	key := project.NewID()[:12]
	h.run = project.Run{Request: request, PlanDigest: digest(doc), ID: key, Objective: goal, State: "planning", Base: base, Tip: base, Branch: "pact/" + key + "/integration"}
	h.run.Log("planning against %s", base)
	if e = h.save(); e != nil {
		return "", e
	}
	ctx, cancel := context.WithTimeout(h.ctx, 10*time.Minute)
	h.cancel = cancel
	number := 0
	for _, seen := range h.workers {
		if time.Since(seen) < project.LeaseTTL {
			number++
		}
	}
	planDoc := h.plan
	go func() {
		defer cancel()
		var p project.Plan
		var err error
		if strings.HasSuffix(strings.ToLower(h.cfg.Plan), ".json") {
			err = json.Unmarshal(doc, &p)
		} else {
			p, err = h.agent.Plan(ctx, snap, goal, planDoc, number)
			if err == nil {
				if problem := p.Validate(); problem != nil {
					p, err = h.agent.Plan(ctx, snap, goal+"\nCorrect invalid plan: "+problem.Error(), planDoc, number)
				}
			}
		}
		if err == nil {
			err = p.Validate()
		}
		if err == nil && h.verify != nil {
			for i := range p.Tasks {
				t := &p.Tasks[i]
				if len(t.Checks) == 0 {
					t.Checks = []string{"Full required test suite on final commit"}
				}
			}
		}
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.run.ID != key || h.run.State != "planning" {
			return
		}
		if err == nil {
			_, err = h.repo.Git(ctx, "", nil, "update-ref", "refs/heads/"+h.run.Branch, base, strings.Repeat("0", len(base)))
		}
		if err != nil {
			h.block(err)
			return
		}
		for _, s := range p.Tasks {
			h.run.Tasks = append(h.run.Tasks, project.Task{Spec: s, State: "pending"})
		}
		h.run.State = "running"
		h.run.Log("scheduled %d tasks", len(p.Tasks))
		h.save()
	}()
	return key, nil
}

func (h *Host) cancelRun(key string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.run.Active() || key != h.run.ID {
		return errors.New("active run ID required")
	}
	if h.cancel != nil {
		h.cancel()
	}
	h.run.State = "cancelled"
	h.run.Log("cancelled by lead")
	for i := range h.run.Tasks {
		t := &h.run.Tasks[i]
		if t.State != "done" {
			t.State = "cancelled"
			t.Token = ""
		}
	}
	return h.save()
}
