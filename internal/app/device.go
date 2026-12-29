package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/vishalshetagar/pact/internal/agent/codex"
	"github.com/vishalshetagar/pact/internal/pairing"
	"github.com/vishalshetagar/pact/internal/project"
	"github.com/vishalshetagar/pact/internal/repository"
	"github.com/vishalshetagar/pact/internal/storage"
)

type permission struct {
	ID, Task, Command, Directory, Reason string
	Expires                              time.Time
}

type deviceControl struct {
	mu         sync.Mutex
	device     string
	remote     *client
	host       *Host
	ctx        context.Context
	stop       context.CancelFunc
	paused     bool
	monitoring bool
	disabled   bool
	leaving    bool
	task       *project.Work
	current    func(string)
	cancel     context.CancelFunc
	cap        string
	tools      []string
	latest     string
	cache      repository.Repo
	approved   [][]string
	pending    *permission
	decision   chan bool
	store      *storage.Store
	runtime    time.Duration
}

func controller(ctx context.Context, stop context.CancelFunc, h *Host, remote *client, checks [][]string) (*deviceControl, error) {
	dir, e := os.MkdirTemp("", "pact-bundles-")
	if e != nil {
		return nil, e
	}
	d := &deviceControl{runtime: 30 * time.Minute, ctx: ctx, stop: stop, host: h, remote: remote, device: "host", cache: repository.Repo{Dir: dir}, approved: checks, cap: "unknown"}
	if remote != nil {
		d.device = pairing.DeviceID(remote.device.Certificate[0])
	}
	d.scanTools()
	return d, nil
}

func detectedTools() []string {
	var tools []string
	for _, name := range []string{"git", "codex", "go", "python", "python3", "node", "npm", "cargo", "java", "dotnet", "make", "pytest"} {
		if _, e := codex.ResolveTool(name); e == nil {
			tools = append(tools, name)
		}
	}
	return tools
}

func (d *deviceControl) scanTools() {
	tools := detectedTools()
	d.mu.Lock()
	d.tools = tools
	d.mu.Unlock()
}

func (d *deviceControl) close() { os.RemoveAll(d.cache.Dir) }

func (d *deviceControl) SetCapacity(value string) {
	d.mu.Lock()
	d.cap = value
	d.mu.Unlock()
	if value == "exhausted" {
		d.checkpoint("Usage limit reached")
	}
	d.announce()
}

func (d *deviceControl) monitor() {
	d.mu.Lock()
	if d.monitoring || d.paused {
		d.mu.Unlock()
		return
	}
	d.monitoring = true
	d.mu.Unlock()
	for d.ctx.Err() == nil {
		ctx, stop := context.WithTimeout(d.ctx, 15*time.Second)
		d.scanTools()
		if value, err := codex.ReadCapacity(ctx); err == nil {
			d.SetCapacity(value)
		} else {
			d.announce()
		}
		stop()
		select {
		case <-d.ctx.Done():
			return
		case <-time.After(2 * time.Minute):
		}
	}
}

func (d *deviceControl) announce() error {
	d.mu.Lock()
	p := project.Presence{Capacity: d.cap, Tools: d.tools, Paused: d.paused, LastTip: d.latest}
	d.mu.Unlock()
	if d.host != nil {
		return d.host.presence(d.device, p)
	}
	return d.remote.call("presence", p, nil)
}

func (d *deviceControl) ready(ctx context.Context) bool {
	d.mu.Lock()
	ok := !d.paused && d.cap != "exhausted"
	d.mu.Unlock()
	if ok {
		return true
	}
	d.announce()
	select {
	case <-ctx.Done():
	case <-time.After(2 * time.Second):
	}
	return false
}

func (d *deviceControl) attach(cancel context.CancelFunc, w *project.Work) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.cancel = cancel
	d.task = w
	if d.paused || d.cap == "exhausted" {
		cancel()
	}
}

func (d *deviceControl) detach() {
	d.mu.Lock()
	d.task = nil
	d.cancel = nil
	d.current = nil
	d.mu.Unlock()
}

func (d *deviceControl) Send(w *project.Work, a project.Action) (any, error) {
	a.ID = w.Task.ID
	a.Token = w.Task.Token
	if d.host != nil {
		return d.host.action(d.device, a)
	}
	var v any
	e := d.remote.call("tool", a, &v)
	return v, e
}

func (d *deviceControl) checkpoint(reason string) {
	d.mu.Lock()
	current, cancel := d.current, d.cancel
	d.mu.Unlock()
	if current != nil {
		current(reason)
	}
	if cancel != nil {
		cancel()
	}
}

func (d *deviceControl) control(op, arg string) (any, error) {
	d.mu.Lock()
	disabled := d.disabled
	d.mu.Unlock()
	if disabled {
		return nil, errors.New("no local worker running on this host")
	}
	switch op {
	case "refresh":
		d.scanTools()
		ctx, cancel := context.WithTimeout(d.ctx, 12*time.Second)
		defer cancel()
		value, err := codex.ReadCapacity(ctx)
		if err == nil {
			d.SetCapacity(value)
		}
		if e := d.announce(); e != nil {
			return nil, e
		}
		d.mu.Lock()
		defer d.mu.Unlock()
		return map[string]any{"tools": d.tools, "capacity": d.cap, "capacity_refreshed": err == nil}, nil
	case "pause", "resume", "leave":
		if op == "leave" && d.remote == nil {
			return nil, errors.New("use stop to close the workstation")
		}
		if op == "resume" && d.remote != nil {
			if e := codex.Probe(d.ctx); e != nil {
				return nil, e
			}
		}
		d.mu.Lock()
		d.paused = op != "resume"
		d.mu.Unlock()
		if op != "resume" {
			d.checkpoint("Paused by owner")
		}
		if op == "leave" {
			e := d.remote.call("leave", nil, nil)
			d.mu.Lock()
			d.leaving = e == nil
			d.mu.Unlock()
			time.AfterFunc(150*time.Millisecond, d.stop)
			return "left", e
		}
		if op == "resume" {
			d.scanTools()
			go d.monitor()
		}
		return op, d.announce()
	case "approvals":
		d.mu.Lock()
		defer d.mu.Unlock()
		if d.pending == nil {
			return "no pending approval", nil
		}
		return *d.pending, nil
	case "approve", "reject":
		d.mu.Lock()
		defer d.mu.Unlock()
		if d.paused || d.pending == nil || d.pending.ID != arg || !time.Now().Before(d.pending.Expires) {
			return nil, errors.New("unknown, expired or consumed approval")
		}
		if d.store != nil {
			if e := d.store.Put("approval/"+arg, map[string]any{"task": d.pending.Task, "expires": d.pending.Expires, "actionDigest": digest([]byte(d.pending.Command + d.pending.Directory)), "decision": op, "at": time.Now().UTC()}); e != nil {
				return nil, e
			}
		}
		d.decision <- op == "approve"
		d.pending = nil
		return "recorded", nil
	}
	return nil, errors.New("unsupported control")
}

func (d *deviceControl) allow(ctx context.Context, dir string, argv []string) bool {
	d.mu.Lock()
	if d.pending != nil || d.task == nil || d.paused || ctx.Err() != nil {
		d.mu.Unlock()
		return false
	}
	req := &permission{project.NewID(), d.task.Task.ID, fmt.Sprintf("%q", argv), dir, "Run once with restricted workspace writes and no network", time.Now().Add(2 * time.Minute)}
	response := make(chan bool, 1)
	d.decision = response
	d.pending = req
	task := d.task
	d.mu.Unlock()
	defer func() {
		d.mu.Lock()
		if d.pending == req {
			d.pending = nil
		}
		d.mu.Unlock()
	}()
	fmt.Printf("Approval %s · %s · %s in %q · expires in 2 minutes\npact approve %s  or  pact reject %s\n", req.ID, req.Task, req.Command, dir, req.ID, req.ID)
	if _, e := d.Send(task, project.Action{Op: "progress", Text: "Waiting for local authorization"}); e != nil {
		return false
	}
	defer func() { _, _ = d.Send(task, project.Action{Op: "progress", Text: "Authorization resolved"}) }()
	select {
	case yes := <-response:
		if !yes || ctx.Err() != nil || !time.Now().Before(req.Expires) {
			return false
		}
		// Confirm the lease is still active before consuming a local grant.
		if d.host != nil {
			return d.host.beat(d.device, task.Task.ID, task.Task.Token) == nil
		}
		return d.remote.beat(d.device, task.Task.ID, task.Task.Token) == nil
	case <-ctx.Done():
	case <-time.After(2 * time.Minute):
	}
	return false
}

func (d *deviceControl) RunCheck(ctx context.Context, dir, text string) (any, error) {
	argv := strings.Fields(text)
	if len(argv) == 0 {
		return nil, errors.New("provide the check command")
	}
	var authorized bool
	for _, check := range d.approved {
		if strings.Join(check, " ") == text {
			argv = check
			authorized = true
			break
		}
	}
	// Approvals never provide a generic shell or a sandbox bypass.
	if !authorized {
		if filepath.Base(argv[0]) != argv[0] {
			return nil, errors.New("check must use a tool name")
		}
		switch argv[0] {
		case "go", "pytest", "cargo", "npm", "dotnet", "make":
		default:
			return nil, errors.New("unsupported test tool")
		}
		if !d.allow(ctx, dir, argv) {
			return nil, errors.New("local owner denied this check")
		}
	}
	// Tests may create build products. Only edits made through scoped tools are collected.
	tmp, e := os.MkdirTemp("", "pact-check-")
	if e != nil {
		return nil, e
	}
	defer os.RemoveAll(tmp)
	if e = os.CopyFS(tmp, os.DirFS(dir)); e != nil {
		return nil, e
	}
	ev, e := codex.CheckCommand(ctx, tmp, argv)
	if e != nil {
		return nil, fmt.Errorf("%w: %s", e, ev.Output)
	}
	return ev, nil
}

func (d *deviceControl) Execute(ctx context.Context, w project.Work) (project.Changes, string, error) {
	if e := d.cache.ImportBundle(ctx, w); e != nil {
		return nil, "", e
	}
	if len(w.Bundle) > 0 {
		d.mu.Lock()
		d.latest = w.Task.Input
		d.mu.Unlock()
		d.announce()
	}
	return (codex.Agent{Device: d}).Execute(ctx, w)
}

func (d *deviceControl) SetCheckpoint(save func(string)) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.current = save
}

func (d *deviceControl) ApprovedChecks() [][]string { return d.approved }
