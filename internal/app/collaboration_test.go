package app

import (
	"testing"

	"github.com/vishalshetagar/pact/internal/project"
)

func TestCapacityAndCheckpoint(t *testing.T) {
	h := testHost(t)
	startTest(t, h)
	must(t, h.presence("A", project.Presence{Capacity: "exhausted"}))
	if w, e := h.poll("A"); e != nil || w != nil {
		t.Fatal("assigned exhausted device")
	}
	must(t, h.presence("A", project.Presence{Capacity: "available"}))
	w, e := h.poll("A")
	must(t, e)
	if w == nil {
		t.Fatal("no eligible work")
	}
	data := []byte("package weather\n")
	req := project.Action{ID: w.Task.ID, Token: w.Task.Token, Op: "save_checkpoint", Text: "partial", Patch: project.Changes{"units.go": &data}}
	_, e = h.action("A", req)
	must(t, e)
	must(t, h.presence("A", project.Presence{Paused: true}))
	replacement, e := h.poll("B")
	must(t, e)
	if replacement == nil || replacement.Task.Attempt != 2 || string(replacement.Files["units.go"]) != string(data) {
		t.Fatal("no handoff")
	}
	if _, e = h.action("A", req); e == nil {
		t.Fatal("stale checkpoint accepted")
	}
}

func TestScopedHistoryAndContract(t *testing.T) {
	h := testHost(t)
	startTest(t, h)
	a, e := h.poll("a")
	must(t, e)
	b, e := h.poll("b")
	must(t, e)
	req := project.Action{ID: a.Task.ID, Token: a.Task.Token, Op: "send_message", Text: "private", To: "b", Request: "stable"}
	_, e = h.action("a", req)
	must(t, e)
	_, e = h.action("a", req)
	must(t, e)
	notes, e := h.readNotes("b", b.Task.ID, 0)
	must(t, e)
	if len(notes) != 1 {
		t.Fatal(notes)
	}
	others, e := h.readNotes("c", "", 0)
	must(t, e)
	if len(others) != 0 {
		t.Fatal("private message leaked")
	}
	_, e = h.action("a", project.Action{ID: a.Task.ID, Token: a.Task.Token, Op: "publish_contract", Text: "revision 2"})
	must(t, e)
	must(t, h.submit("b", project.Result{ID: b.Task.ID, Token: b.Task.Token}))
	if h.status().Run.Tasks[1].State != "pending" {
		t.Fatal("stale interface accepted")
	}
}
