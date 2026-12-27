package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/gofrs/flock"
	"github.com/spf13/cobra"
	"github.com/zalando/go-keyring"

	"github.com/vishalshetagar/pact/internal/agent/codex"
	"github.com/vishalshetagar/pact/internal/discovery"
	"github.com/vishalshetagar/pact/internal/pairing"
	"github.com/vishalshetagar/pact/internal/project"
	"github.com/vishalshetagar/pact/internal/storage"
)

func joinCLI(c *cobra.Command, args []string) error {
	ctx, cancel := context.WithCancel(c.Context())
	defer cancel()
	var name string
	var e error
	if len(args) > 0 {
		name = args[0]
	} else {
		name, e = browse(ctx)
		if e != nil {
			return e
		}
	}
	addr, _ := c.Flags().GetString("address")
	if addr == "" {
		fmt.Println("Looking for workstation…")
		addr, e = discovery.Resolve(ctx, name)
		if e != nil {
			return e
		}
	}
	der, e := probe(addr)
	if e != nil {
		return e
	}
	dir, e := workerState(name)
	if e != nil {
		return e
	}
	store, e := storage.Open(dir)
	if e != nil {
		return e
	}
	defer store.Close()
	lock := flock.New(filepath.Join(dir, "device.lock"))
	ok, e := lock.TryLock()
	if e != nil {
		return e
	}
	if !ok {
		return errors.New("device already joined")
	}
	defer lock.Unlock()
	var pin string
	if e = store.Get("pin", &pin); e == nil && pin != digest(der) {
		return errors.New("host identity changed, verify the host before joining under a new workstation name")
	} else if e != nil && !errors.Is(e, sql.ErrNoRows) {
		return e
	}
	key := "worker-" + pairing.DeviceID(der)
	cert, e := pairing.Identity(key)
	if e != nil {
		return e
	}
	wc, e := deviceClient(ctx, endpoint{Addr: addr, Cert: der}, cert)
	if e != nil {
		return e
	}
	wc.rediscover = name
	defer wc.closeSocket()
	if pin == "" {
		pw, err := password("Workstation password: ")
		if err != nil {
			return err
		}
		e = wc.enroll(name, pw)
		clear(pw)
		if e != nil {
			return e
		}
		if e = store.Put("pin", digest(der)); e != nil {
			return e
		}
	}
	var info struct {
		Name, Project     string
		History, GoChecks bool
	}
	if e = wc.call("info", nil, &info); e != nil {
		return e
	}
	if info.Name != name {
		return pairing.ErrAuth
	}
	fmt.Printf("Verified %q / %q · Git history transfer %v · Device %s\n", name, info.Project, info.History, pairing.DeviceID(cert.Certificate[0]))
	values, _ := c.Flags().GetStringArray("allow-check")
	checks, e := readCommands(values)
	if e != nil {
		return e
	}
	if len(values) == 0 && info.GoChecks {
		checks = [][]string{{"go", "test", "-count=1", "./..."}}
	}
	fmt.Printf("The team will use your Codex account for this connection. Edits stay in temporary directories. Automatic sandbox checks: %q\n", checks)
	allow := confirm("Authorize project work until you disconnect? Choose N to stay paused.")
	if allow {
		if err := codex.Probe(ctx); err != nil {
			fmt.Printf("Device paused. Resolve the local setup problem, then use pact resume: %v\n", err)
			allow = false
		}
	}
	device, e := controller(ctx, cancel, nil, wc, checks)
	if e != nil {
		return e
	}
	defer device.close()
	device.paused = !allow
	device.store = store
	device.runtime, _ = c.Flags().GetDuration("task-timeout")
	if device.runtime <= 0 {
		return errors.New("task timeout must be positive")
	}
	e = device.serveWorker(Config{Name: name}, store)
	device.mu.Lock()
	left := device.leaving
	device.mu.Unlock()
	if left {
		store.Exec("DELETE FROM settings WHERE k='pin'")
		keyring.Delete(pairing.Vault, key)
	}
	return e
}

func browse(ctx context.Context) (string, error) {
	entries, e := searchLAN(ctx)
	if e != nil {
		return "", e
	}
	if len(entries) == 0 {
		return "", errors.New("no workstations discovered")
	}
	for i, name := range entries {
		fmt.Printf("%d. %s\n", i+1, project.CleanText(name))
	}
	fmt.Print("Select workstation: ")
	var i int
	if _, e := fmt.Scanln(&i); e != nil || i < 1 || i > len(entries) {
		return "", errors.New("invalid selection")
	}
	return entries[i-1], nil
}

func searchLAN(ctx context.Context) ([]string, error) {
	return discovery.Names(ctx, 3*time.Second)
}
