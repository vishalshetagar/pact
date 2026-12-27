package repository_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/vishalshetagar/pact/internal/demo"
	"github.com/vishalshetagar/pact/internal/project"
)

func TestBatchIntegrationPreservesBlobsAndModes(t *testing.T) {
	ctx := t.Context()
	repo, err := demo.Create(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) []byte {
		t.Helper()
		b, err := repo.Git(ctx, "", nil, args...)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	git("update-index", "--chmod=+x", "weather_test.go")
	git("commit", "-qm", "executable fixture")
	tip := strings.TrimSpace(string(git("rev-parse", "HEAD")))
	script := []byte("new script\r\n")
	binary := []byte{0, 1, 2, 13, 10, 255}
	empty := []byte{}
	changes := project.Changes{"weather_test.go": &script, "path with spaces/data.bin": &binary, "plan.json": nil, "-empty": &empty}
	var paths []string
	for name := range changes {
		paths = append(paths, name)
	}
	task := project.Task{Spec: project.Spec{ID: "files", Paths: paths}, Input: tip, Owner: "worker"}
	commit, err := repo.Integrate(ctx, "run", tip, &task, changes)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range changes {
		if want != nil && !bytes.Equal(git("cat-file", "blob", commit+":"+name), *want) {
			t.Errorf("blob changed: %s", name)
		}
	}
	tree := string(git("ls-tree", "-r", commit))
	if strings.Contains(tree, "plan.json") || !strings.HasPrefix(string(git("ls-tree", commit, "--", "weather_test.go")), "100755 ") {
		t.Fatalf("unexpected tree: %s", tree)
	}
	if head := strings.TrimSpace(string(git("rev-parse", "HEAD"))); head != tip {
		t.Fatal("HEAD changed")
	}
}
