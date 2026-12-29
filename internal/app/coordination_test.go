package app

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/vishalshetagar/pact/internal/project"
	"github.com/vishalshetagar/pact/internal/repository"
	"github.com/vishalshetagar/pact/internal/transport"
)

func assigned(t *testing.T, h *Host, who string) *project.Work {
	t.Helper()
	w, err := h.poll(who)
	must(t, err)
	if w == nil {
		t.Fatalf("no assignment for %s", who)
	}
	return w
}

func changeFor(w *project.Work) project.Result {
	v := project.Result{ID: w.Task.ID, Token: w.Task.Token, Summary: "fixture result"}
	if len(w.Task.Paths) > 0 {
		data := []byte("package weather\n// " + w.Task.ID + "\n")
		v.Changes = project.Changes{w.Task.Paths[0]: &data}
	}
	return v
}

func TestEmptyImplementationDoesNotStopOtherWorker(t *testing.T) {
	h := testHost(t)
	startTest(t, h)
	a, b := assigned(t, h, "a"), assigned(t, h, "b")
	must(t, h.submit("a", project.Result{ID: a.Task.ID, Token: a.Task.Token, Summary: "empty"}))
	must(t, h.beat("b", b.Task.ID, b.Task.Token))
	if h.status().Run.Tasks[0].State != "failed" {
		t.Fatal("accepted empty changes")
	}
}

func TestIndependentFailureAndPinnedRecovery(t *testing.T) {
	h := testHost(t)
	startTest(t, h)
	a, b := assigned(t, h, "a"), assigned(t, h, "b")
	must(t, h.submit("a", project.Result{ID: a.Task.ID, Token: a.Task.Token, Problem: "missing implementation"}))
	if h.status().Run.State != "running" {
		t.Fatal("interrupted independent work")
	}
	must(t, h.credit("b", "Example Dev <b@example.org>"))
	if h.credit("b", "Example Dev <b@example.org>\nOther: bad") == nil {
		t.Fatal("accepted injected trailer")
	}
	must(t, h.submit("b", changeFor(b)))
	r := h.status().Run
	if r.State != "blocked" || r.Task(b.Task.ID).State != "done" {
		t.Fatal(r)
	}
	msg, err := h.repo.Git(h.ctx, "", nil, "show", "-s", "--format=%B", r.Tip)
	must(t, err)
	if !strings.Contains(string(msg), "Co-authored-by: Example Dev <b@example.org>") {
		t.Fatal(string(msg))
	}
	// Reopen a blocked run using its durable snapshot.
	next := &Host{ctx: h.ctx, repo: h.repo, store: h.store, cfg: h.cfg, workers: map[string]time.Time{}}
	must(t, next.restore())
	must(t, next.resumeRun("retry", "", ""))
	if next.run.Tip != r.Tip || next.run.ID != r.ID || next.run.Task(b.Task.ID).State != "done" {
		t.Fatal("lost integrated work")
	}
	retry := assigned(t, next, "c")
	if retry.Task.Attempt != 2 || retry.Task.ID != a.Task.ID || retry.Task.Token == a.Task.Token || len(retry.Context) != 0 {
		t.Fatal("wrong recovery scope")
	}
	must(t, next.submit("c", changeFor(retry)))
	verify := assigned(t, next, "c")
	if len(verify.Context) != 2 {
		t.Fatal("missing prerequisites")
	}
	must(t, next.submit("c", changeFor(verify)))
	if next.status().Run.State != "review" {
		t.Fatal("failed to finish")
	}
}

func TestReassignRestoresCheckpointAndRejectsOldLease(t *testing.T) {
	h := testHost(t)
	startTest(t, h)
	a := assigned(t, h, "a")
	data := []byte("package weather\n// draft")
	_, err := h.action("a", project.Action{Op: "save_checkpoint", ID: a.Task.ID, Token: a.Task.Token, Text: "draft", Automatic: true, Patch: project.Changes{"units.go": &data}})
	must(t, err)
	if err = h.resumeRun("reassign", a.Task.ID, "b"); err == nil {
		t.Fatal("offline target")
	}
	must(t, h.presence("b", project.Presence{Capacity: "available"}))
	must(t, h.resumeRun("reassign", a.Task.ID, "b"))
	if h.submit("a", changeFor(a)) == nil {
		t.Fatal("old lease accepted")
	}
	b := assigned(t, h, "b")
	if b.Task.ID != a.Task.ID || string(b.Files["units.go"]) != string(data) || len(b.History) != 0 || len(b.Task.ChangedFiles) != 1 {
		t.Fatal("missing checkpoint or noisy history")
	}
}

func TestInboxIsolationAndPinnedTopics(t *testing.T) {
	h := testHost(t)
	startTest(t, h)
	a := assigned(t, h, "a")
	s := &server{host: h}
	for _, op := range []string{"retry", "recover", "credit", "reassign", "stop", "history"} {
		if _, err := s.workerRequest("a", transport.Packet{Kind: op}); err == nil {
			t.Fatal("granted lead access", op)
		}
	}
	post := func(op, topic, text string) {
		_, err := h.action("a", project.Action{Op: op, Topic: topic, Text: text, ID: a.Task.ID, Token: a.Task.Token})
		must(t, err)
	}
	_, err := h.channel("host", "message", project.Message{Text: "avoid engine", To: "range"})
	must(t, err)
	post("publish_contract", "event", "old")
	post("publish_contract", "color", "blue")
	post("publish_contract", "event", "new")
	for range 65 {
		post("record_decision", "", "later")
	}
	_, err = h.store.Exec("INSERT INTO history(run,task,author,kind,recipient,body,msgid) VALUES('other','range','a','send_message','','stale','unrelated')")
	must(t, err)
	payload, _ := json.Marshal(map[string]string{"To": "range", "Text": "targeted", "Author": "host"})
	_, err = s.workerRequest("a", transport.Packet{Kind: "message", Payload: payload})
	must(t, err)
	b := assigned(t, h, "b")
	var got []string
	for _, n := range b.History {
		got = append(got, n.Body)
		if n.Body == "targeted" && n.Author != "a" {
			t.Fatal("spoofed author")
		}
	}
	body := strings.Join(got, " ")
	if !strings.Contains(body, "avoid engine") || !strings.Contains(body, "[event] new") || !strings.Contains(body, "[color] blue") || !strings.Contains(body, "targeted") || strings.Contains(body, "old") || strings.Contains(body, "stale") {
		t.Fatal(body)
	}
	last := b.History[len(b.History)-1].Sequence
	post("notify_lead", "", "please review")
	page, err := h.channel("b", "inbox", project.Message{After: last - 1})
	must(t, err)
	if notes := page.([]project.Note); len(notes) != 1 || notes[0].Body != "targeted" {
		t.Fatal(page)
	}
	page, err = h.channel("host", "inbox", project.Message{After: last})
	must(t, err)
	if notes := page.([]project.Note); len(notes) != 1 || notes[0].Body != "please review" {
		t.Fatal(page)
	}
	page, err = h.channel("other", "inbox", project.Message{After: last - 1})
	must(t, err)
	if len(page.([]project.Note)) != 0 {
		t.Fatal("recipient leak")
	}
}

func TestMissingToolMovesWorkAndRecoveryRechecksTip(t *testing.T) {
	h := testHost(t)
	h.checks = [][]string{{"go", "test"}}
	failed := false
	h.verify = func(ctx context.Context, r repository.Repo, tip string, cmds [][]string) ([]project.Evidence, error) {
		ev := project.Evidence{Commit: tip, Command: cmds[0]}
		if !failed {
			failed = true
			ev.Exit = -1
			return []project.Evidence{ev}, errors.New("sandbox unavailable")
		}
		return []project.Evidence{ev}, nil
	}
	startTest(t, h)
	a := assigned(t, h, "a")
	_, err := h.action("a", project.Action{ID: a.Task.ID, Token: a.Task.Token, Op: "usage", Usage: project.Tokens{Total: 42, Input: 30, Output: 12}})
	must(t, err)
	must(t, h.submit("a", project.Result{ID: a.Task.ID, Token: a.Task.Token, Problem: "unavailable", MissingTool: "go"}))
	if h.status().Run.Tasks[0].Waiting == "" {
		t.Fatal("missing capability invisible")
	}
	must(t, h.presence("b", project.Presence{Tools: []string{"go"}}))
	b := assigned(t, h, "b")
	if b.Task.ID != a.Task.ID || b.Task.Attempt != 2 {
		t.Fatal("failed transfer")
	}
	other := assigned(t, h, "a")
	must(t, h.submit("b", changeFor(b)))
	must(t, h.submit("a", changeFor(other)))
	check := assigned(t, h, "a")
	must(t, h.submit("a", changeFor(check)))
	waitState := func(want string) {
		t.Helper()
		for range 250 {
			if h.status().Run.State == want {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("want %s got %+v", want, h.status().Run)
	}
	waitState("blocked")
	h.checks = [][]string{{"other"}}
	if h.resumeRun("recover", "", "") == nil {
		t.Fatal("changed checks accepted")
	}
	h.checks = [][]string{{"go", "test"}}
	must(t, h.resumeRun("recover", "", ""))
	waitState("review")
	saved, err := h.store.Latest()
	must(t, err)
	if len(saved.Evidence) != 2 || saved.Evidence[1].Exit != 0 || saved.Evidence[1].Commit != saved.Tip || saved.Report().Observed.Total != 42 {
		t.Fatal("missing durable evidence")
	}
}
