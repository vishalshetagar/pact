package app

import (
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/vishalshetagar/pact/internal/project"
)

// Exercise the host with more simultaneous claims than archive preparation slots.
func TestConcurrentAssignmentsAndIntegration(t *testing.T) {
	h := testHost(t)
	const count = 8
	var plan project.Plan
	for i := range count {
		name := fmt.Sprintf("part%d", i)
		plan.Tasks = append(plan.Tasks, project.Spec{ID: name, Goal: "Implement " + name, Paths: []string{name + ".go"}})
	}
	raw, err := json.Marshal(plan)
	must(t, err)
	h.local = map[string]string{"plan.json": string(raw)}
	startTest(t, h)
	var wg sync.WaitGroup
	jobs := make(chan *project.Work, count)
	for i := range count {
		wg.Go(func() {
			name := fmt.Sprintf("worker%d", i)
			deadline := time.Now().Add(15 * time.Second)
			for time.Now().Before(deadline) {
				job, err := h.poll(name)
				if err != nil {
					t.Error(err)
					return
				}
				if job != nil {
					jobs <- job
					return
				}
				time.Sleep(10 * time.Millisecond)
			}
			t.Errorf("%s could not get a lease", name)
		})
	}
	wg.Wait()
	close(jobs)
	if len(jobs) != count {
		t.Fatalf("got %d of %d claims", len(jobs), count)
	}
	claimed := map[string]bool{}
	for job := range jobs {
		task := job.Task
		if claimed[task.ID] {
			t.Fatalf("duplicate claim for %s", task.ID)
		}
		claimed[task.ID] = true
		wg.Go(func() {
			data := []byte("package weather\n// " + task.ID + "\n")
			result := project.Result{ID: task.ID, Token: task.Token, Summary: task.ID, Changes: project.Changes{task.Paths[0]: &data}}
			if err := h.submit(task.Owner, result); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	run := h.status().Run
	if run.State != "review" {
		t.Fatalf("run %s: %s", run.State, run.Detail)
	}
	files, err := h.repo.Snapshot(t.Context(), run.Tip)
	must(t, err)
	for _, task := range plan.Tasks {
		if len(files[task.Paths[0]]) == 0 {
			t.Fatalf("lost changes from %s", task.ID)
		}
	}
	head, err := h.repo.Ref(t.Context(), "HEAD")
	must(t, err)
	if head != run.Base {
		t.Fatal("owner checkout changed")
	}
}

func TestDiscardPreparedWorkAfterPause(t *testing.T) {
	h := testHost(t)
	startTest(t, h)
	w, _, err := h.reserveWork("a")
	must(t, err)
	if w == nil {
		t.Fatal("expected reservation")
	}
	must(t, h.presence("a", project.Presence{Paused: true}))
	next, err := h.poll("b")
	must(t, err)
	if next == nil || next.Task.ID != w.Task.ID || next.Task.Token == w.Task.Token {
		t.Fatal("expected replacement lease")
	}
	stale, err := h.finishWork(w, fmt.Errorf("old Git operation failed"))
	must(t, err)
	if stale != nil || h.preparing != 0 {
		t.Fatal("stale work or leaked slot")
	}
	must(t, h.beat("b", next.Task.ID, next.Task.Token))
}
