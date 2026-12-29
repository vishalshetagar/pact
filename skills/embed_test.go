package skills

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstall(t *testing.T) {
	home := t.TempDir()
	dir, err := Install(home)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = Install(home); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "references", "worker.md"))
	if err != nil || string(b) != Worker || !strings.Contains(Worker, "publish_contract") {
		t.Fatal("worker protocol differs")
	}
	f := filepath.Join(dir, "SKILL.md")
	if err = os.WriteFile(f, []byte("local version"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = Install(home); err == nil {
		t.Fatal("customized skill replaced")
	}
	if got, _ := os.ReadFile(f); string(got) != "local version" {
		t.Fatal("user edits lost")
	}
}
