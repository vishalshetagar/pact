package codex

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/vishalshetagar/pact/internal/project"
)

func must(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}

func TestScopedTools(t *testing.T) {
	rt := &runtimeTask{ctx: t.Context(), dir: t.TempDir(), work: &project.Work{Task: project.Task{Spec: project.Spec{Paths: []string{"lib"}}}}}
	for _, f := range []string{"../x", ".git/HEAD", "other.go"} {
		if _, e := rt.use("write_file", "", toolInput{Path: f, Text: "bad"}); e == nil {
			t.Fatal(f)
		}
	}
	_, e := rt.use("write_file", "", toolInput{Path: "lib/x.go", Text: "package x"})
	must(t, e)
	raw, _ := json.Marshal(fields{"tool": "read_file", "arguments": fields{"path": "lib/x.go"}})
	msg, e := rt.dispatch(raw)
	must(t, e)
	b, _ := json.Marshal(msg)
	if !strings.Contains(string(b), "package x") {
		t.Fatal("failed read")
	}
}

func TestSchemas(t *testing.T) {
	for _, schema := range []string{planSchema, taskSchema} {
		if !json.Valid([]byte(schema)) {
			t.Fatal("invalid schema")
		}
	}
}
