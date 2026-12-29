package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/vishalshetagar/pact/internal/project"
)

func Probe(ctx context.Context) error {
	ctx, stop := context.WithTimeout(ctx, 30*time.Second)
	defer stop()
	dir, e := os.MkdirTemp("", "pact-preflight-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(dir)
	a, e := openApp(ctx, dir)
	if e != nil {
		return e
	}
	defer a.close()
	var reply struct {
		Thread  struct{ ID string }
		Sandbox struct {
			Type          string
			NetworkAccess bool
		}
	}
	if e = a.call("thread/start", threadOptions(&runtimeTask{ctx: ctx, dir: dir, work: &project.Work{}}), &reply); e != nil {
		return e
	}
	if reply.Thread.ID == "" || reply.Sandbox.Type != "readOnly" || reply.Sandbox.NetworkAccess {
		return errors.New("read-only worker isolation unavailable")
	}
	var status struct {
		Account            *json.RawMessage
		RequiresOpenaiAuth bool
	}
	if e = a.call("account/read", fields{"refreshToken": false}, &status); e != nil {
		return e
	}
	if status.RequiresOpenaiAuth && status.Account == nil {
		return errors.New("run codex login before participating")
	}
	var check struct {
		Exit *int `json:"exitCode"`
	}
	git, e := exec.LookPath("git")
	if e != nil {
		return e
	}
	if e = a.call("command/exec", fields{"command": []string{git, "--version"}, "cwd": dir, "timeoutMs": 12000, "sandboxPolicy": sandbox(dir, true)}, &check); e != nil {
		return e
	}
	if check.Exit == nil || *check.Exit != 0 {
		return errors.New("sandbox cannot run git")
	}
	return nil
}

// Windows installers can update the system PATH after the worker starts.
// Resolve the official Go location without trusting a path from a peer.
func ResolveTool(name string) (string, error) {
	path, err := exec.LookPath(name)
	if err != nil && runtime.GOOS == "windows" && name == "go" {
		if root := os.Getenv("ProgramFiles"); filepath.IsAbs(root) {
			return exec.LookPath(filepath.Join(root, "Go", "bin", "go.exe"))
		}
	}
	return path, err
}

func CheckCommand(ctx context.Context, dir string, command []string) (project.Evidence, error) {
	ev := project.Evidence{Command: command, Exit: -1}
	if len(command) == 0 {
		return ev, errors.New("no test command")
	}
	exe, e := ResolveTool(command[0])
	if e != nil {
		return ev, e
	}
	argv := append([]string{exe}, command[1:]...)
	ctx, stop := context.WithTimeout(ctx, 6*time.Minute)
	defer stop()
	app, e := openApp(ctx, dir)
	if e != nil {
		return ev, e
	}
	defer app.close()
	var out struct {
		ExitCode       *int
		Stdout, Stderr string
	}
	temp := filepath.Join(dir, ".pact-check-cache")
	if _, err := os.Lstat(temp); !errors.Is(err, os.ErrNotExist) {
		return ev, errors.New("reserved check cache exists")
	}
	if err := os.Mkdir(temp, 0700); err != nil {
		return ev, err
	}
	defer os.RemoveAll(temp)
	env := map[string]string{"GOCACHE": filepath.Join(temp, "go"), "TMPDIR": temp, "TMP": temp, "TEMP": temp, "GOWORK": "off", "GOPROXY": "off", "GOTOOLCHAIN": "local", "PYTHONDONTWRITEBYTECODE": "1"}
	e = app.call("command/exec", fields{"command": argv, "cwd": dir, "timeoutMs": 300000, "env": env, "sandboxPolicy": sandbox(dir, true)}, &out)
	if e != nil {
		return ev, e
	}
	if out.ExitCode == nil {
		return ev, errors.New("sandbox returned no exit code")
	}
	ev.Exit = *out.ExitCode
	text := project.CleanText(strings.TrimSpace(out.Stdout + "\n" + out.Stderr))
	if len(text) > 4000 {
		text = text[len(text)-4000:]
	}
	ev.Output = text
	if strings.Contains(out.Stdout, "--- SKIP:") || strings.Contains(out.Stdout, "[no tests to run]") {
		return ev, errors.New("required tests skipped")
	}
	if ev.Exit != 0 {
		return ev, fmt.Errorf("check %q exited %d", command, ev.Exit)
	}
	if filepath.Base(command[0]) == "go" && len(command) > 1 && command[1] == "test" && !strings.Contains(out.Stdout, "ok  ") {
		return ev, errors.New("no passing Go test packages reported")
	}
	return ev, nil
}
