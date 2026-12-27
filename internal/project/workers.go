package project

import (
	"slices"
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
	own, online := scores[who]
	var better []Presence
	for worker, score := range scores {
		if score > own {
			better = append(better, profiles[worker])
		}
	}
	return func(task *Task) bool {
		if !online || !hasTools(profiles[who], task.Tools) {
			return false
		}
		for _, p := range better {
			if hasTools(p, task.Tools) {
				return false
			}
		}
		return true
	}
}

func hasTools(p Presence, required []string) bool {
	for _, name := range required {
		if !slices.Contains(p.Tools, name) {
			return false
		}
	}
	return true
}
