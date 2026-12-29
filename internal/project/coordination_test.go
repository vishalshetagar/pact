package project

import (
	"testing"
	"time"
)

func TestReserveSpecialistForReadyWork(t *testing.T) {
	now := time.Now()
	workers := map[string]time.Time{"A": now, "B": now}
	profiles := map[string]Presence{"A": {Tools: []string{"go"}, LastTip: "tip"}, "B": {}}
	for _, first := range []string{"A", "B"} {
		r := Run{State: "running", Tip: "tip", Tasks: []Task{
			{Spec: Spec{ID: "ui", Paths: []string{"ui"}}, State: "pending"},
			{Spec: Spec{ID: "engine", Paths: []string{"engine"}, Tools: []string{"go"}}, State: "pending"},
		}}
		second := "A"
		if first == "A" {
			second = "B"
		}
		for _, w := range []string{first, second} {
			if r.Choose(w, now, r.WorkerFilter(w, now, workers, profiles)) == nil {
				t.Fatalf("idle %s", w)
			}
		}
		if r.Task("engine").Owner != "A" || r.Task("ui").Owner != "B" {
			t.Fatal(r.Tasks)
		}
	}
}

func TestLeaseTiming(t *testing.T) {
	now := time.Now()
	r := Run{Tasks: []Task{{State: "running"}, {State: "pending"}}}
	r.Observe(now)
	r.Tasks[1].State = "running"
	r.Observe(now.Add(2 * time.Second))
	r.Tasks[0].State = "done"
	r.Observe(now.Add(5 * time.Second))
	r.Tasks[1].State = "done"
	r.Observe(now.Add(6 * time.Second))
	r.Observe(now.Add(time.Hour))
	if v := r.Report().Timing; v.ParallelMS != 3000 || v.BusyMS != 6000 || v.WorkerMS != 9000 {
		t.Fatal(v)
	}
}

func TestUsageCumulativeSnapshots(t *testing.T) {
	r := Run{}
	s := Sample{Task: "ui", Device: "a", Attempt: 1, Tokens: Tokens{Input: 50, Cached: 20, Output: 12, Reasoning: 5, Total: 62}}
	if !r.Record(s) || r.Record(s) {
		t.Fatal("duplicate snapshot")
	}
	old := s
	s.Total += 4
	s.Output += 4
	if !r.Record(s) || r.Record(old) {
		t.Fatal("cumulative regression")
	}
	s.Device = "b"
	s.Attempt = 2
	r.Record(s)
	s.Cached = 500
	if r.Record(s) {
		t.Fatal("invalid cached input")
	}
	rep := r.Report()
	if len(rep.Attempts) != 2 || rep.Observed.Total != 132 || rep.Observed.Uncached != 60 || rep.Observed.Output != 32 || rep.ByDevice["a"].Reasoning != 5 {
		t.Fatal(rep)
	}
}
