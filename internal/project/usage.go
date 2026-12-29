package project

import "time"

// Codex reports cumulative totals per ephemeral thread. Cached input and
// reasoning are subsets of input and output respectively.
type Tokens struct {
	Input     int64 `json:"inputTokens"`
	Cached    int64 `json:"cachedInputTokens"`
	Output    int64 `json:"outputTokens"`
	Reasoning int64 `json:"reasoningOutputTokens"`
	Total     int64 `json:"totalTokens"`
}

type Sample struct {
	Task     string `json:"task"`
	Device   string `json:"device"`
	Attempt  int    `json:"attempt"`
	Planning bool   `json:"planning,omitempty"`
	Tokens
}

func (r *Run) Record(s Sample) bool {
	if s.Total <= 0 || s.Total > 1e12 || s.Cached < 0 || s.Reasoning < 0 || s.Input < s.Cached || s.Output < s.Reasoning || s.Input > s.Total || s.Output > s.Total {
		return false
	}
	for i, old := range r.Usage {
		if old.Task == s.Task && old.Attempt == s.Attempt && old.Device == s.Device && old.Planning == s.Planning {
			if s.Total < old.Total || s == old {
				return false
			}
			r.Usage[i] = s
			return true
		}
	}
	r.Usage = append(r.Usage, s)
	return true
}

type Totals struct {
	Tokens
	Uncached int64 `json:"uncachedInputTokens"`
}

func (t *Totals) add(v Tokens) {
	t.Input += v.Input
	t.Cached += v.Cached
	t.Uncached += v.Input - v.Cached
	t.Output += v.Output
	t.Reasoning += v.Reasoning
	t.Total += v.Total
}

// Timing measures wall time with leases, not CPU or inference time.
// Record changes in parallelism whenever the host saves a state transition.
type Timing struct {
	AsOf       time.Time `json:"as_of,omitzero"`
	Leases     int       `json:"leases"`
	BusyMS     int64     `json:"busy_ms"`
	ParallelMS int64     `json:"parallel_ms"`
	WorkerMS   int64     `json:"worker_ms"`
}

func (r *Run) Observe(now time.Time) {
	t := &r.Timing
	if !t.AsOf.IsZero() && now.After(t.AsOf) && t.Leases > 0 {
		elapsed := now.UnixMilli() - t.AsOf.UnixMilli()
		t.BusyMS += elapsed
		t.WorkerMS += int64(t.Leases) * elapsed
		if t.Leases >= 2 {
			t.ParallelMS += elapsed
		}
	}
	t.AsOf = now.UTC()
	t.Leases = 0
	for _, task := range r.Tasks {
		if task.State == "running" {
			t.Leases++
		}
	}
}

type Report struct {
	Timing   Timing            `json:"timing"`
	Run      string            `json:"run"`
	Observed Totals            `json:"observed"`
	ByDevice map[string]Totals `json:"by_device"`
	Attempts []Sample          `json:"attempts"`
}

func (r Run) Report() Report {
	out := Report{Timing: r.Timing, Run: r.ID, ByDevice: map[string]Totals{}, Attempts: r.Usage}
	for _, s := range r.Usage {
		t := out.ByDevice[s.Device]
		t.add(s.Tokens)
		out.ByDevice[s.Device] = t
		out.Observed.add(s.Tokens)
	}
	return out
}
