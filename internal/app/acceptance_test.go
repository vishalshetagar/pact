package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vishalshetagar/pact/internal/pairing"
	"github.com/vishalshetagar/pact/internal/project"
)

func TestFourDeviceWorkstation(t *testing.T) {
	h := testHost(t)
	ctx := t.Context()
	spec := project.Plan{}
	for _, name := range []string{"core", "provider", "security", "fixtures"} {
		spec.Tasks = append(spec.Tasks, project.Spec{ID: name, Goal: "Add " + name, Paths: []string{name + ".go"}})
	}
	spec.Tasks = append(spec.Tasks, project.Spec{ID: "verify", Goal: "Validate all four", Needs: []string{"core", "provider", "security", "fixtures"}})
	doc, e := json.Marshal(spec)
	must(t, e)
	h.local = map[string]string{"plan.json": string(doc)}
	auth, e := pairing.Register(h.cfg.Name, []byte("four machines"))
	must(t, e)
	cert, e := pairing.MakeIdentity()
	must(t, e)
	srv := &server{host: h, auth: &auth, stop: func() {}}
	listener, addr, e := srv.listen("127.0.0.1", cert, false)
	must(t, e)
	defer listener.Close()
	defer srv.disconnect()
	var pcs []*client
	for range 3 {
		device, err := pairing.MakeIdentity()
		must(t, err)
		pc, err := deviceClient(ctx, endpoint{Addr: addr, Cert: cert.Certificate[0]}, device)
		must(t, err)
		must(t, pc.enroll(h.cfg.Name, []byte("four machines")))
		must(t, pc.call("presence", project.Presence{Capacity: "available", Tools: []string{"go"}}, nil))
		defer pc.closeSocket()
		pcs = append(pcs, pc)
	}
	must(t, h.presence("host", project.Presence{Capacity: "available"}))
	startTest(t, h)
	primary, e := h.poll("host")
	must(t, e)
	if primary == nil {
		t.Fatal("host did not participate")
	}
	var jobs []*project.Work
	for _, pc := range pcs {
		w, err := pc.poll("")
		must(t, err)
		if w == nil {
			t.Fatal("missing parallel assignment")
		}
		jobs = append(jobs, w)
	}
	if len(h.status().Workers) != 4 {
		t.Fatal("not four ready workers")
	}
	// Route operator messages through the same authenticated peer session.
	var seq int64
	must(t, pcs[0].call("message", project.Message{To: jobs[2].Task.ID, Text: "Confirm the interface"}, &seq))
	var inbox []project.Note
	must(t, pcs[2].call("inbox", project.Message{}, &inbox))
	if len(inbox) != 1 || inbox[0].Author != jobs[0].Task.Owner || inbox[0].Sequence != seq {
		t.Fatal(inbox)
	}
	must(t, pcs[1].call("inbox", project.Message{}, &inbox))
	if len(inbox) != 0 {
		t.Fatal("private message was broadcast")
	}
	if pcs[1].call("recover", nil, nil) == nil {
		t.Fatal("peer gained host control")
	}
	// B publishes a contract and D learns about it while still running.
	publish := project.Action{ID: jobs[0].Task.ID, Token: jobs[0].Task.Token, Op: "publish_contract", Text: "WeatherResponse v2"}
	must(t, pcs[0].call("tool", publish, nil))
	read := func(w *project.Work) project.Action {
		return project.Action{ID: w.Task.ID, Token: w.Task.Token, Op: "read_messages", After: seq}
	}
	_, e = h.action("host", read(primary))
	must(t, e)
	var activity project.Activity
	must(t, pcs[2].call("activity", nil, &activity))
	if len(activity.Tasks) != 5 || len(activity.Contracts) != 1 || activity.Contracts[0].Body != publish.Text {
		t.Fatal(activity)
	}
	var messages []project.Note
	must(t, pcs[2].call("tool", read(jobs[2]), &messages))
	if len(messages) != 1 || messages[0].Body != publish.Text {
		t.Fatal("missing contract")
	}
	// C checkpoints before pausing. Another machine must obtain the partial edit.
	draft := []byte("package weather\n// work in progress\n")
	must(t, pcs[1].call("tool", project.Action{ID: "security", Token: jobs[1].Task.Token, Op: "save_checkpoint", Text: "partial", Patch: project.Changes{"security.go": &draft}}, nil))
	must(t, pcs[1].call("presence", project.Presence{Paused: true}, nil))
	result := func(w *project.Work) project.Result {
		value := []byte("package weather\n// " + w.Task.ID + "\n")
		return project.Result{ID: w.Task.ID, Token: w.Task.Token, Summary: "completed", Changes: project.Changes{w.Task.Paths[0]: &value}}
	}
	if pcs[1].submit("", result(jobs[1])) == nil {
		t.Fatal("accepted stale paused task")
	}
	must(t, h.submit("host", result(primary)))
	must(t, pcs[0].submit("", result(jobs[0])))
	must(t, pcs[2].submit("", result(jobs[2])))
	// Reopen the durable host and reconnect the same device identities.
	srv.disconnect()
	must(t, listener.Close())
	next := &Host{ctx: ctx, repo: h.repo, store: h.store, cfg: h.cfg, local: h.local, workers: map[string]time.Time{}}
	must(t, next.restore())
	srv = &server{host: next, auth: &auth, stop: func() {}}
	second, addr, e := srv.listen("127.0.0.1", cert, false)
	must(t, e)
	defer second.Close()
	defer srv.disconnect()
	worker := pcs[0]
	worker.closeSocket()
	worker.ep.Addr = addr
	resumed, e := worker.poll("")
	must(t, e)
	if resumed == nil || string(resumed.Files["security.go"]) != string(draft) {
		t.Fatal("handoff did not survive restart")
	}
	must(t, worker.submit("", result(resumed)))
	check, e := worker.poll("")
	must(t, e)
	if check == nil || check.Task.ID != "verify" {
		t.Fatal("no final verification")
	}
	for _, task := range spec.Tasks[:4] {
		if len(check.Files[task.Paths[0]]) == 0 {
			t.Fatal(task.ID)
		}
	}
	must(t, worker.submit("", project.Result{ID: check.Task.ID, Token: check.Task.Token, Summary: "all files present"}))
	if next.status().Run.State != "review" {
		t.Fatal("not ready")
	}
	tip, e := next.repo.Ref(ctx, "HEAD")
	must(t, e)
	if tip != next.status().Run.Base {
		t.Fatal("original branch changed")
	}
}

func TestOneTimeLocalGrant(t *testing.T) {
	h := testHost(t)
	startTest(t, h)
	w, e := h.poll("host")
	must(t, e)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	d, e := controller(ctx, cancel, h, nil, nil)
	must(t, e)
	defer d.close()
	d.attach(cancel, w)
	for _, decision := range []string{"approve", "reject"} {
		result := make(chan bool, 1)
		go func() { result <- d.allow(ctx, "fixture", []string{"go", "test"}) }()
		var pending permission
		for i := 0; i < 200; i++ {
			v, e := d.control("approvals", "")
			must(t, e)
			if p, ok := v.(permission); ok {
				pending = p
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		if pending.ID == "" {
			t.Fatal("no approval")
		}
		if _, e = d.control(decision, "wrong"); e == nil {
			t.Fatal("wrong approval consumed")
		}
		_, e = d.control(decision, pending.ID)
		must(t, e)
		if <-result != (decision == "approve") {
			t.Fatal("wrong authorization result")
		}
		if _, e = d.control("approve", pending.ID); e == nil {
			t.Fatal("replayed approval")
		}
	}
}

func TestLocalPlanUnchanged(t *testing.T) {
	h := testHost(t)
	file := filepath.Join(h.repo.Dir, "ignored.md")
	h.plans = []string{"ignored.md"}
	h.local = map[string]string{"ignored.md": "the original plan"}
	must(t, os.WriteFile(file, []byte("updated contents"), 0600))
	got, e := h.document(project.Snapshot{})
	must(t, e)
	if got != "the original plan" {
		t.Fatal(fmt.Sprintf("plan mutation: %s", got))
	}
}
