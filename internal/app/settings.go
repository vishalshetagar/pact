package app

import (
	"bufio"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/vishalshetagar/pact/internal/project"
	"github.com/vishalshetagar/pact/internal/repository"
	"github.com/vishalshetagar/pact/internal/storage"
)

func projectRoot(ctx context.Context) (repository.Repo, string, error) {
	b, e := exec.CommandContext(ctx, "git", "rev-parse", "--show-toplevel").Output()
	if e != nil {
		return repository.Repo{}, "", errors.New("run inside a Git repository")
	}
	dir := filepath.Clean(strings.TrimSpace(string(b)))
	home := os.Getenv("PACT_HOME")
	if home == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return repository.Repo{}, "", err
		}
		home = filepath.Join(base, "pact")
	}
	hash := sha256.Sum256([]byte(dir))
	return repository.Repo{Dir: dir}, filepath.Join(home, fmt.Sprintf("%x", hash[:16])), nil
}

func password(label string) ([]byte, error) {
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return nil, errors.New("a terminal is required for the hidden password prompt")
	}
	for {
		fmt.Print(label)
		b, e := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Println()
		if e != nil || len(b) >= 10 && len(b) <= 72 {
			return b, e
		}
		clear(b)
		fmt.Println("Use 10 to 72 bytes. Each English letter or digit counts as one byte. Some symbols use more. Try again.")
	}
}

func confirm(msg string) bool {
	fmt.Print(msg, " [y/N] ")
	v, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	return strings.EqualFold(strings.TrimSpace(v), "y")
}

func workerControl(route string) bool {
	switch route {
	case "activity", "message", "inbox", "usage", "refresh", "pause", "resume", "leave", "approve", "reject", "approvals", "status", "agents", "tasks", "logs":
		return true
	}
	return false
}

func stateHome() (string, error) {
	if override := os.Getenv("PACT_HOME"); override != "" {
		return filepath.Abs(override)
	}
	home, e := os.UserConfigDir()
	return filepath.Join(home, "pact"), e
}

func workerState(name string) (string, error) {
	home, e := stateHome()
	if e != nil {
		return "", e
	}
	return filepath.Join(home, "devices", digest([]byte(name))[:32]), nil
}

func location(ctx context.Context, name, command string) (string, error) {
	if repo, dir, e := projectRoot(ctx); e == nil && repo.Dir != "" {
		if _, err := os.Stat(filepath.Join(dir, "state.sqlite")); err == nil {
			st, err := storage.Open(dir)
			if err != nil {
				return "", err
			}
			var cfg Config
			var ep endpoint
			ok := st.Get("config", &cfg) == nil && (name == "" || cfg.Name == name)
			running := st.Get("endpoint", &ep) == nil
			st.Close()
			if ok && (running || !workerControl(command) || command == "status" || command == "logs" || command == "usage") {
				return dir, nil
			}
		}
	}
	if !workerControl(command) {
		return "", errors.New("run in the workstation repository")
	}
	home, e := stateHome()
	if e != nil {
		return "", e
	}
	dirs, _ := filepath.Glob(filepath.Join(home, "devices", "*", "state.sqlite"))
	var found string
	for _, d := range dirs {
		db, err := storage.Open(filepath.Dir(d))
		if err != nil {
			continue
		}
		var cfg Config
		var ep endpoint
		ok := db.Get("config", &cfg) == nil && (cfg.Name == name || name == "") && db.Get("endpoint", &ep) == nil
		db.Close()
		if ok {
			if found != "" {
				return "", errors.New("select a workstation with --workstation NAME")
			}
			found = filepath.Dir(d)
		}
	}
	if found == "" {
		return "", errors.New("no active workstation here")
	}
	return found, nil
}

func configure(c *cobra.Command, store *storage.Store, repo repository.Repo, cfg *Config, creating bool) (inputs, error) {
	var in inputs
	if creating {
		docs, _ := c.Flags().GetStringArray("plan")
		local, _ := c.Flags().GetStringArray("local-plan")
		if len(docs)+len(local) == 0 {
			docs = []string{"planning/IMPLEMENTATION.md"}
		}
		in.Local = map[string]string{}
		for _, name := range docs {
			in.Plans = append(in.Plans, filepath.ToSlash(name))
		}
		if len(local) > 0 {
			root, e := os.OpenRoot(repo.Dir)
			if e != nil {
				return in, e
			}
			defer root.Close()
			for _, path := range local {
				path = filepath.ToSlash(path)
				if !project.SafePath(path) || !filepath.IsLocal(path) {
					return in, errors.New("use safe local plan paths under the repository")
				}
				info, e := root.Lstat(path)
				if e != nil || !info.Mode().IsRegular() || info.Size() > 128<<10 {
					return in, errors.New("local plan must be a regular file up to 128 KiB")
				}
				raw, e := root.ReadFile(path)
				if e != nil {
					return in, e
				}
				fmt.Printf("Local plan %q (%d bytes)\\n%s\n", path, len(raw), project.CleanText(string(raw)))
				in.Plans = append(in.Plans, path)
				in.Local[path] = string(raw)
			}
			if !confirm("Share these frozen documents with this workstation's workers and their model providers?") {
				return in, errors.New("local import declined")
			}
		}
		cfg.Plan = in.Plans[0]
		base, e := repo.Ref(c.Context(), "HEAD")
		if e != nil {
			return in, e
		}
		snap, e := repo.Snapshot(c.Context(), base)
		if e != nil {
			return in, e
		}
		if _, e = (&Host{plans: in.Plans, local: in.Local}).document(snap); e != nil {
			return in, e
		}
		in.History, _ = c.Flags().GetBool("share-history")
		if in.History && !confirm("Give enrolled teammates access to all Git history reachable from the run commit?") {
			return in, errors.New("history sharing declined")
		}
	} else {
		if e := store.Get("inputs", &in); e != nil && !errors.Is(e, sql.ErrNoRows) {
			return in, e
		}
	}
	values, _ := c.Flags().GetStringArray("check")
	if len(values) > 0 {
		v, e := readCommands(values)
		if e != nil {
			return in, e
		}
		in.Checks = v
	}
	if len(in.Checks) == 0 {
		if _, e := os.Stat(filepath.Join(repo.Dir, "go.mod")); e == nil {
			in.Checks = [][]string{{"go", "test", "-count=1", "./..."}}
		}
	}
	return in, store.Put("inputs", in)
}

type inputs struct {
	Plans   []string
	Local   map[string]string
	Checks  [][]string
	History bool
}

func readCommands(values []string) ([][]string, error) {
	var out [][]string
	for _, raw := range values {
		var argv []string
		if strings.HasPrefix(raw, "[") {
			if err := json.Unmarshal([]byte(raw), &argv); err != nil {
				return nil, err
			}
		} else {
			argv = strings.Fields(raw)
		}
		if len(argv) == 0 || argv[0] == "" {
			return nil, errors.New("empty check")
		}
		out = append(out, argv)
	}
	return out, nil
}
