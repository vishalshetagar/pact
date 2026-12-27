//go:build !windows

package distribution

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigureShell(t *testing.T) {
	for _, tc := range []struct{ shell, file string }{
		{"bash", ".bashrc"}, {"zsh", ".zshrc"}, {"fish", ".config/fish/conf.d/pact.fish"}, {"sh", ".profile"},
	} {
		t.Run(tc.shell, func(t *testing.T) {
			home := filepath.Join(t.TempDir(), "home with spaces")
			t.Setenv("HOME", home)
			t.Setenv("SHELL", "/bin/"+tc.shell)
			t.Setenv("ZDOTDIR", "")
			t.Setenv("XDG_CONFIG_HOME", "")
			profile := filepath.Join(home, tc.file)
			if err := os.MkdirAll(filepath.Dir(profile), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(profile, []byte("# existing setting"), 0600); err != nil {
				t.Fatal(err)
			}
			bin := filepath.Join(home, ".local", "bin")
			for range 2 {
				if err := configurePath(bin); err != nil {
					t.Fatal(err)
				}
			}
			raw, err := os.ReadFile(profile)
			if err != nil || !strings.HasPrefix(string(raw), "# existing setting") || strings.Count(string(raw), "# Pact CLI") != 1 {
				t.Fatalf("profile: %v %s", err, raw)
			}
			if tc.shell != "fish" {
				cmd := exec.Command("sh", "-c", `. "$1"; . "$1"; echo "$PATH"`, "sh", profile)
				if out, err := cmd.CombinedOutput(); err != nil || strings.Count(string(out), bin) != 1 {
					t.Fatalf("path: %v %s", err, out)
				}
			}
		})
	}
}
