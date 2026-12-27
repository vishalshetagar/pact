package app

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/vishalshetagar/pact/internal/demo"
	"github.com/vishalshetagar/pact/internal/pairing"
	"github.com/vishalshetagar/pact/internal/project"
)

// Hold the two independent tasks at a barrier. The test must fail if a
// scheduler regression causes a single worker to receive both sequentially.
type barrierAgent struct {
	started chan string
	release chan struct{}
}

func (a *barrierAgent) Plan(_ context.Context, _ project.Snapshot, _, _ string, _ int) (project.Plan, error) {
	var p project.Plan
	err := json.Unmarshal([]byte(demo.Plan), &p)
	return p, err
}

func (a *barrierAgent) Execute(ctx context.Context, w project.Work) (project.Changes, string, error) {
	if w.Task.ID == "checks" {
		if len(w.Context) != 2 || w.Files["units.go"] == nil || w.Files["range.go"] == nil {
			return nil, "", errors.New("missing dependency")
		}
		return nil, "both changes available", nil
	}
	select {
	case a.started <- w.Task.Owner:
	case <-ctx.Done():
		return nil, "", ctx.Err()
	}
	select {
	case <-a.release:
	case <-ctx.Done():
		return nil, "", ctx.Err()
	}
	data := []byte("package weather\n")
	return project.Changes{w.Task.Paths[0]: &data}, w.Task.ID + " ready", nil
}

func TestOnePromptTwoAutomaticWorkers(t *testing.T) {
	h := testHost(t)
	ctx, stop := context.WithTimeout(t.Context(), 20*time.Second)
	defer stop()
	h.cfg.Plan = "weather_test.go" // exercise the planner instead of the precomputed JSON path
	a := &barrierAgent{make(chan string, 2), make(chan struct{})}
	h.agent = a
	authRecord, e := pairing.Register(h.cfg.Name, []byte("correct horse"))
	must(t, e)
	srv := &server{host: h, stop: stop, auth: &authRecord}
	cert, e := pairing.MakeIdentity()
	must(t, e)
	listener, addr, e := srv.listen("127.0.0.1", cert, false)
	must(t, e)
	defer listener.Close()
	exit := make(chan error, 2)
	for range 2 {
		device, err := pairing.MakeIdentity()
		must(t, err)
		wc, err := deviceClient(ctx, endpoint{Addr: addr, Cert: cert.Certificate[0]}, device)
		must(t, err)
		must(t, wc.enroll(h.cfg.Name, []byte("correct horse")))
		go func() { exit <- workLoop(ctx, wc, "", a) }()
	}
	_, e = h.start("Implement the weather application")
	must(t, e)
	workers := map[string]bool{}
	for range 2 {
		select {
		case owner := <-a.started:
			workers[owner] = true
		case err := <-exit:
			t.Fatalf("worker exited: %v", err)
		case <-ctx.Done():
			t.Fatal("tasks failed to overlap")
		}
	}
	if len(workers) != 2 {
		t.Fatal("same owner")
	}
	close(a.release)
	for {
		r := h.status().Run
		if r.State == "review" {
			break
		}
		if r.State == "blocked" {
			t.Fatal(r.Detail)
		}
		select {
		case <-ctx.Done():
			t.Fatal("no completion")
		case <-time.After(50 * time.Millisecond):
		}
	}
	stop()
	for range 2 {
		select {
		case <-exit:
		case <-time.After(3 * time.Second):
			t.Fatal("worker did not stop")
		}
	}
}
