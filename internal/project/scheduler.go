package project

import (
	"time"
)

func (r *Run) eligible(s *Task) bool {
	if s.State != "pending" {
		return false
	}
	for _, k := range s.Needs {
		if dependency := r.Task(k); dependency == nil || dependency.State != "done" {
			return false
		}
	}
	for _, t := range r.Tasks {
		if t.State == "running" && overlap(s.Paths, t.Paths) {
			return false
		}
	}
	return true
}

// Choose leases a ready task on the longest remaining dependency chain.
func (r *Run) Choose(who string, now time.Time, allowed func(*Task) bool) *Task {
	if r.State != "running" {
		return nil
	}
	for _, s := range r.Tasks {
		if s.State == "running" && s.Owner == who {
			return nil
		}
	}
	dependents := make(map[string][]string, len(r.Tasks))
	for i := range r.Tasks {
		t := &r.Tasks[i]
		for _, need := range t.Needs {
			dependents[need] = append(dependents[need], t.ID)
		}
	}
	rank := make(map[string]int, len(r.Tasks))
	var depth func(string) int
	depth = func(k string) int {
		if rank[k] > 0 {
			return rank[k]
		}
		score := 1
		for _, next := range dependents[k] {
			score = max(score, depth(next)+1)
		}
		rank[k] = score
		return score
	}
	var s *Task
	for i := range r.Tasks {
		next := &r.Tasks[i]
		if r.eligible(next) && (allowed == nil || allowed(next)) && (s == nil || depth(next.ID) > depth(s.ID)) {
			s = next
		}
	}
	if s != nil {
		s.Progress = ""
		s.Target = ""
		s.Started = now
		s.State = "running"
		s.Owner = who
		s.Attempt++
		s.Token = NewID()
		s.Input = r.Tip
		s.Until = now.Add(LeaseTTL)
		r.Log("%s assigned to %s (attempt %d)", s.ID, who, s.Attempt)
		return s
	}
	return nil
}

func (r *Run) Expire(now time.Time) bool {
	if r.State != "running" {
		return false
	}
	changed := false
	for i := range r.Tasks {
		t := &r.Tasks[i]
		if t.State != "running" || now.Before(t.Until) {
			continue
		}
		changed = true
		r.Log("%s lost its lease on %s", t.ID, t.Owner)
		t.Token = ""
		t.State = "pending"
		t.Owner = ""
		if t.Attempt-t.RetryBase >= 3 {
			t.State = "failed"
			t.Retry = "lease expired three times"
		}
	}
	if changed {
		r.SettleFailures()
	}
	return changed
}

// SettleFailures lets unrelated chains finish, but never advances a failed run to review.
func (r *Run) SettleFailures() {
	if r.State != "running" {
		return
	}
	var failed *Task
	for i := range r.Tasks {
		t := &r.Tasks[i]
		if t.State == "running" || r.eligible(t) {
			return
		}
		if t.State == "failed" || t.State == "interrupted" {
			failed = t
		}
	}
	if failed != nil {
		r.State = "blocked"
		r.Detail = failed.ID + ": " + failed.Retry
		r.Log("blocked: %s", r.Detail)
	}
}
