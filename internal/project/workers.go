package project

import (
	"slices"
	"strings"
	"time"
)

// WorkerFilter scores available workers once per poll. A task can wait for
// a better equipped worker only if that worker has checked in recently.
func (r *Run) WorkerFilter(who string, now time.Time, seen map[string]time.Time, profiles map[string]Presence) func(*Task) bool {
	scores := make(map[string]int, len(seen))
	for worker, last := range seen {
		p := profiles[worker]
		if now.Sub(last) >= 2*time.Second || p.Paused || p.Capacity == "exhausted" {
			continue
		}
		score := 100
		if p.LastTip != "" && p.LastTip == r.Tip {
			score += 2
		}
		if p.Capacity == "constrained" {
			score -= 20
		}
		scores[worker] = score
	}
	for i := range r.Tasks {
		t := &r.Tasks[i]
		if _, ok := scores[t.Owner]; !ok {
			continue
		}
		if t.State == "running" {
			delete(scores, t.Owner)
		} else {
			scores[t.Owner]--
		}
	}
	// Reserve a uniquely capable idle worker for its exclusive ready work.
	reserved := map[string]bool{}
	for i := range r.Tasks {
		t := &r.Tasks[i]
		if !r.eligible(t) {
			continue
		}
		only := ""
		for w := range scores {
			if CanWork(w, profiles[w], t) {
				if only != "" {
					only = ""
					break
				}
				only = w
			}
		}
		if only != "" {
			reserved[only] = true
		}
	}
	own, online := scores[who]
	var better []string
	for worker, score := range scores {
		if !reserved[worker] && (score > own || reserved[who]) {
			better = append(better, worker)
		}
	}
	return func(task *Task) bool {
		if !online || !CanWork(who, profiles[who], task) {
			return false
		}
		for _, p := range better {
			if CanWork(p, profiles[p], task) {
				return false
			}
		}
		return true
	}
}

func CanWork(who string, p Presence, task *Task) bool {
	return (task.Target == "" || task.Target == who) && !p.Paused && p.Capacity != "exhausted" && hasTools(p, task.Tools)
}

func (r *Run) WaitingFor(t *Task, workers []Worker) string {
	if t.State != "pending" {
		return ""
	}
	for _, k := range t.Needs {
		if dep := r.Task(k); dep == nil || dep.State != "done" {
			return "dependency " + k
		}
	}
	for _, other := range r.Tasks {
		if other.State == "running" && overlap(t.Paths, other.Paths) {
			return "paths held by " + other.ID
		}
	}
	for _, w := range workers {
		if CanWork(w.Name, w.Presence, t) {
			return ""
		}
	}
	if t.Target != "" {
		return "target device " + t.Target
	}
	if len(t.Tools) > 0 {
		return "available device with " + strings.Join(t.Tools, ", ")
	}
	return "available device"
}

func hasTools(p Presence, required []string) bool {
	for _, name := range required {
		if !slices.Contains(p.Tools, name) {
			return false
		}
	}
	return true
}
