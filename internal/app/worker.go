package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/vishalshetagar/pact/internal/agent/codex"
	"github.com/vishalshetagar/pact/internal/pairing"
	"github.com/vishalshetagar/pact/internal/project"
	"github.com/vishalshetagar/pact/internal/storage"
)

type executor interface {
	Execute(context.Context, project.Work) (project.Changes, string, error)
}

type peer interface {
	poll(string) (*project.Work, error)
	beat(string, string, string) error
	submit(string, project.Result) error
}

func workLoop(ctx context.Context, p peer, name string, a executor) error {
	device, _ := a.(*deviceControl)
	for ctx.Err() == nil {
		if device != nil && !device.ready(ctx) {
			continue
		}
		w, e := p.poll(name)
		if e != nil {
			if c, ok := p.(*client); ok && c.reconnect() {
				continue
			}
			return e
		}
		if w == nil {
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(800 * time.Millisecond):
				continue
			}
		}
		fmt.Printf("Assigned %s · %q\n", w.Task.ID, w.Task.Goal)
		limit := 30 * time.Minute
		if device != nil {
			limit = device.runtime
		}
		job, stop := context.WithTimeout(ctx, limit)
		done := make(chan struct{})
		go func() {
			defer close(done)
			ticker := time.NewTicker(5 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-job.Done():
					return
				case <-ticker.C:
					if p.beat(name, w.Task.ID, w.Task.Token) != nil {
						stop()
						return
					}
				}
			}
		}()
		if device != nil {
			device.attach(stop, w)
		}
		changes, summary, e := a.Execute(job, *w)
		if device != nil {
			device.detach()
		}
		cancelled := job.Err() == context.Canceled
		stop()
		<-done
		if ctx.Err() != nil {
			return nil
		}
		if cancelled {
			continue
		}
		v := project.Result{ID: w.Task.ID, Token: w.Task.Token, Summary: summary, Changes: changes}
		if len(summary) > 8192 {
			e = errors.New("handoff exceeds 8 KiB")
		}
		if e != nil {
			var missing *codex.MissingTool
			if errors.As(e, &missing) {
				v.MissingTool = missing.Name
			}
			v.Transient = errors.Is(e, context.DeadlineExceeded) || strings.Contains(e.Error(), "before replying") || strings.Contains(e.Error(), "temporarily unavailable")
			v.Changes = nil
			v.Summary = ""
			v.Problem = string(bytes.ToValidUTF8([]byte(fmt.Sprintf("%.1000s", e)), nil))
		}
		if err := p.submit(name, v); err != nil {
			if c, ok := p.(*client); ok && ctx.Err() == nil {
				if c.submit(name, v) == nil {
					continue
				}
			}
			fmt.Printf("Result not accepted: %q\n", err.Error())
			continue
		}
		fmt.Printf("Submitted %s\n", v.ID)
	}
	return nil
}

func (d *deviceControl) serveWorker(cfg Config, store *storage.Store) error {
	crt, e := pairing.MakeIdentity()
	if e != nil {
		return e
	}
	s := &server{owner: d, stop: d.stop, admin: project.NewID() + project.NewID()}
	local, addr, e := s.listen("ipc", crt, true)
	if e != nil {
		return e
	}
	defer local.Close()
	if e = store.Put("config", cfg); e != nil {
		return e
	}
	if e = store.Put("endpoint", endpoint{addr, s.admin, crt.Certificate[0]}); e != nil {
		return e
	}
	defer store.Exec("DELETE FROM settings WHERE k='endpoint'")
	if e = d.announce(); e != nil {
		return e
	}
	go d.monitor()
	fmt.Println("Connected. Use pact pause, resume or leave in a second terminal. Ctrl+C disconnects.")
	return workLoop(d.ctx, d.remote, d.device, d)
}
