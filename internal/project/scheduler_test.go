package project

import (
	"testing"
	"time"
)

func TestLeases(t *testing.T) {
	now := time.Now()
	r := Run{State: "running"}
	for _, s := range []Spec{{ID: "a", Paths: []string{"cmd"}}, {ID: "b", Paths: []string{"CMD/main.go"}}, {ID: "c", Needs: []string{"a"}}, {ID: "d", Paths: []string{"other"}}} {
		r.Tasks = append(r.Tasks, Task{Spec: s, State: "pending"})
	}
	a := r.Choose("1", now, nil)
	old := a.Token
	if r.Choose("1", now, nil) != nil || r.Choose("2", now, nil).ID != "d" || r.Choose("3", now, nil) != nil {
		t.Fatal("duplicate or conflicting claim")
	}
	if r.Expire(now.Add(time.Second)) || !r.Expire(now.Add(LeaseTTL)) {
		t.Fatal("incorrect lease timing")
	}
	a = r.Choose("2", now.Add(LeaseTTL), nil)
	if a.ID != "a" || a.Token == old || a.Attempt != 2 {
		t.Fatal("stale generation")
	}
}

func TestWorkerFilter(t *testing.T) {
	now := time.Now()
	r := Run{Tip: "commit"}
	workers := map[string]time.Time{"a": now, "b": now}
	profiles := map[string]Presence{"a": {Tools: []string{"go"}, Capacity: "constrained"}, "b": {Tools: []string{"python"}}}
	allowed := r.WorkerFilter("a", now, workers, profiles)
	if !allowed(&Task{Spec: Spec{Tools: []string{"go"}}}) {
		t.Fatal("deferred to a worker without Go")
	}
	if allowed(&Task{}) {
		t.Fatal("ignored better available worker")
	}
	if allowed(&Task{Spec: Spec{Tools: []string{"python"}}}) {
		t.Fatal("assigned unavailable tool")
	}
	workers["b"] = now.Add(-3 * time.Second)
	if !r.WorkerFilter("a", now, workers, profiles)(&Task{}) {
		t.Fatal("stale worker prevented progress")
	}
}

func TestCriticalPathFirst(t *testing.T) {
	r := Run{State: "running"}
	for _, s := range []Spec{{ID: "short"}, {ID: "root"}, {ID: "middle", Needs: []string{"root"}}, {ID: "last", Needs: []string{"middle"}}} {
		r.Tasks = append(r.Tasks, Task{Spec: s, State: "pending"})
	}
	if tsk := r.Choose("a", time.Now(), nil); tsk == nil || tsk.ID != "root" {
		t.Fatalf("unexpected assignment: %+v", tsk)
	}
}
