package repository

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/vishalshetagar/pact/internal/project"
)

func must(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}

func TestSnapshotAndScopes(t *testing.T) {
	for _, name := range []string{"../bad", "/root", "c:/settings", ".git/HEAD", ".CODEX/config.toml", "x/.env", "a\\foo", "NUL", "x/./y", "a\u0000"} {
		if ValidateFiles(project.Snapshot{name: nil}) == nil {
			t.Fatal(name)
		}
	}
	if ValidateFiles(project.Snapshot{"a": nil, "A/b": nil}) == nil {
		t.Fatal("case insensitive directory collision")
	}
	s := project.Snapshot{"dir/a": []byte("A"), "readme": []byte("x")}
	dir, e := Checkout(s)
	must(t, e)
	defer os.RemoveAll(dir)
	must(t, os.Remove(filepath.Join(dir, "dir", "a")))
	must(t, os.WriteFile(filepath.Join(dir, "dir", "new"), []byte{}, 0600))
	spec := project.Spec{Paths: []string{"dir"}}
	delta, e := ReadChanges(dir, s, spec)
	must(t, e)
	if len(delta) != 2 || delta["dir/a"] != nil || delta["dir/new"] == nil {
		t.Fatal(delta)
	}
	must(t, os.Remove(filepath.Join(dir, "readme")))
	if _, e = ReadChanges(dir, s, spec); e == nil {
		t.Fatal("out-of-scope deletion")
	}
}
