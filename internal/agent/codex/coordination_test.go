package codex

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/vishalshetagar/pact/internal/project"
)

func TestWindowsGoAfterInstallation(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows default installation")
	}
	root := t.TempDir()
	t.Setenv("PATH", root)
	t.Setenv("ProgramFiles", root)
	if _, err := ResolveTool("go"); err == nil {
		t.Fatal("reported nonexistent Go")
	}
	bin := filepath.Join(root, "Go", "bin")
	must(t, os.MkdirAll(bin, 0700))
	want := filepath.Join(bin, "go.exe")
	must(t, os.WriteFile(want, nil, 0700))
	got, err := ResolveTool("go")
	must(t, err)
	if got != want {
		t.Fatal(got)
	}
}

func TestOrganizationCreditsRespectSpendControls(t *testing.T) {
	for _, tc := range []struct{ response, want string }{
		{`{"ordinaryUsageAllowed":false,"rateLimits":{"credits":{"hasCredits":true,"unlimited":true},"secondary":{"usedPercent":100}}}`, "available"},
		{`{"rateLimits":{"spendControlReached":true,"credits":{"hasCredits":true,"unlimited":true}}}`, "exhausted"},
		{`{"ordinaryUsageAllowed":false,"rateLimits":{"credits":{"hasCredits":true,"unlimited":false}}}`, "exhausted"},
		{`{"rateLimits":{"secondary":{"usedPercent":100}}}`, "exhausted"},
		{`{"rateLimits":{"primary":{"usedPercent":92}}}`, "constrained"},
	} {
		var l limits
		must(t, json.Unmarshal([]byte(tc.response), &l))
		if got := l.capacity(); got != tc.want {
			t.Fatalf("%s: %s", tc.response, got)
		}
	}
}

type localDevice struct {
	Device
	cmd   [][]string
	after int64
}

func (d *localDevice) ApprovedChecks() [][]string { return d.cmd }
func (d *localDevice) RunCheck(context.Context, string, string) (any, error) {
	return nil, errors.New("check failed")
}
func (d *localDevice) Send(w *project.Work, a project.Action) (any, error) {
	d.after = a.After
	if a.After < 8 {
		return []project.Note{{Sequence: 8, Body: "revise cut event"}}, nil
	}
	return []project.Note{}, nil
}

func TestDeferredVerificationAndInbox(t *testing.T) {
	const check = "pact-nonexistent-12345 test"
	d := &localDevice{cmd: [][]string{strings.Fields(check)}}
	w := &project.Work{Collaboration: true, RequiredChecks: d.cmd}
	rt := runtimeTask{ctx: t.Context(), device: d, work: w, dir: t.TempDir(), cursor: 6}
	if _, err := rt.check(check); err == nil {
		t.Fatal("verification bypass")
	}
	w.Task.Paths = []string{"ui"}
	v, err := rt.check(check)
	must(t, err)
	if v.(fields)["passed"] != false || v.(fields)["status"] != "deferred" {
		t.Fatal(v)
	}
	if _, err = rt.check(check + " extra"); err == nil {
		t.Fatal("command mismatch bypassed")
	}
	d.cmd = nil
	if _, err = rt.check(check); err == nil {
		t.Fatal("unapproved check bypassed")
	}
	reply, err := rt.dispatch([]byte(`{"tool":"list_files","arguments":{}}`))
	must(t, err)
	b, _ := json.Marshal(reply)
	if !strings.Contains(string(b), "revise cut event") || d.after != 6 || rt.cursor != 8 {
		t.Fatal(string(b))
	}
	_, err = rt.dispatch([]byte(`{"tool":"read_messages","arguments":{}}`))
	must(t, err)
	if d.after != 8 {
		t.Fatal("cursor reset")
	}
}

func TestPlanContextBudgetAndUnicodePaging(t *testing.T) {
	doc := "Shared rules\n\n" + strings.Repeat("irrelevant paragraph 🎮\n\n", 1000) + "## Scoring\nAward points for a blue wire."
	excerpt := planExcerpt(doc, project.Spec{ID: "scoring", Goal: "Add scoring"})
	if !strings.Contains(excerpt, "blue wire") || len(excerpt) > 4400 {
		t.Fatal("lost relevant section")
	}
	var buf strings.Builder
	for buf.Len() < len(doc) {
		page, err := planPage(doc, int64(buf.Len()))
		must(t, err)
		buf.WriteString(page["text"].(string))
		if buf.Len() != page["next"].(int) {
			t.Fatal("bad offset")
		}
	}
	if buf.String() != doc {
		t.Fatal("lost plan text")
	}
}
