package app

import (
	"bytes"
	"context"
	"crypto/tls"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/gofrs/flock"
	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/vishalshetagar/pact/internal/agent/codex"
	"github.com/vishalshetagar/pact/internal/discovery"
	"github.com/vishalshetagar/pact/internal/pairing"
	"github.com/vishalshetagar/pact/internal/project"
	"github.com/vishalshetagar/pact/internal/storage"
)

func serveCLI(c *cobra.Command, args []string) error {
	ctx, stop := context.WithCancel(c.Context())
	defer stop()
	repo, dir, e := projectRoot(ctx)
	if e != nil {
		return e
	}
	if e = os.MkdirAll(dir, 0700); e != nil {
		return e
	}
	lock := flock.New(filepath.Join(dir, "host.lock"))
	ok, e := lock.TryLock()
	if e != nil {
		return e
	}
	if !ok {
		return errors.New("host already running")
	}
	defer lock.Unlock()
	store, e := storage.Open(dir)
	if e != nil {
		return e
	}
	defer store.Close()
	var cfg Config
	e = store.Get("config", &cfg)
	creating := c.Name() == "create"
	if creating {
		if e == nil {
			return fmt.Errorf("workstation already exists, run pact host %q", cfg.Name)
		}
		if !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		cfg.Name = args[0]
		if strings.TrimSpace(cfg.Name) != cfg.Name || cfg.Name == "" || len(cfg.Name) > 50 || strings.ContainsAny(cfg.Name, ".\\") || strings.IndexFunc(cfg.Name, unicode.IsControl) >= 0 {
			return errors.New("choose a name up to 50 bytes without dots or backslashes")
		}

	} else if e != nil || cfg.Name != args[0] {
		return errors.New("no matching workstation, use pact create NAME --plan PATH first")
	}
	in, e := configure(c, store, repo, &cfg, creating)
	if e != nil {
		return e
	}
	ip, _ := c.Flags().GetString("lan")
	ip, e = lanAddress(ip)
	if e != nil {
		return e
	}
	var auth *pairing.Enrollment
	var crt tls.Certificate
	var iface net.Interface
	if ip != "" {
		iface, e = discovery.Interface(ip)
		if e != nil {
			return e
		}
		var reg pairing.Registration
		var passwordBytes []byte
		rotate, _ := c.Flags().GetBool("rotate-password")
		if rotate || store.Get("registration", &reg) != nil {
			fmt.Println("Choose a unique password of 10 to 72 bytes for joining this workstation.")
			pw, err := password("New workstation password: ")
			if err != nil {
				return err
			}
			second, err := password("Repeat password: ")
			if err != nil {
				clear(pw)
				return err
			}
			match := bytes.Equal(pw, second)
			clear(second)
			if !match {
				clear(pw)
				return errors.New("passwords differ")
			}
			passwordBytes = pw
		}
		auth, e = pairing.LoadEnrollment(store, cfg.Name, passwordBytes)
		clear(passwordBytes)
		if e != nil {
			return e
		}
		var hostKey string
		if e = store.Get("hostkey", &hostKey); errors.Is(e, sql.ErrNoRows) {
			hostKey = "host-" + project.NewID()
			e = store.Put("hostkey", hostKey)
		}
		if e != nil {
			return e
		}
		crt, e = pairing.Identity(hostKey)
		if e != nil {
			return e
		}

		fmt.Println("Joined workers receive the Git archive and may submit changes. Only invite trusted teammates.")
	}
	if e = store.Put("config", cfg); e != nil {
		return e
	}
	h := &Host{ctx: ctx, cfg: cfg, store: store, repo: repo, agent: codex.Agent{}, workers: map[string]time.Time{}, plans: in.Plans, local: in.Local, checks: in.Checks, shareHistory: in.History, verify: checkSuite}
	if e = h.restore(); e != nil {
		return e
	}
	owner, e := controller(ctx, stop, h, nil, in.Checks)
	if e != nil {
		return e
	}
	defer owner.close()
	owner.store = store
	owner.runtime, _ = c.Flags().GetDuration("task-timeout")
	if owner.runtime <= 0 {
		return errors.New("task timeout must be positive")
	}
	owner.disabled = true
	server := &server{host: h, admin: project.NewID() + project.NewID(), auth: auth, stop: stop, owner: owner}
	if er := store.Get("closed", &server.closed); er != nil && !errors.Is(er, sql.ErrNoRows) {
		return er
	}
	defer server.disconnect()
	if ip == "" {
		crt, e = pairing.MakeIdentity()
	}
	if e != nil {
		return e
	}
	local, addr, e := server.listen("ipc", crt, true)
	if e != nil {
		return e
	}
	defer local.Close()
	if e = store.Put("endpoint", endpoint{addr, server.admin, crt.Certificate[0]}); e != nil {
		return e
	}
	defer store.Exec("DELETE FROM settings WHERE k='endpoint'")
	fmt.Printf("pact  ·  %s  ·  %s\n", cfg.Name, repo.Dir)
	if ip != "" {
		lan, address, err := server.listen(ip, crt, false)
		if err != nil {
			return err
		}
		defer lan.Close()
		fmt.Printf("Join at %s\nFingerprint  %s\n", address, pairing.Fingerprint(crt.Certificate[0]))
		_, port, _ := net.SplitHostPort(address)
		num, _ := strconv.Atoi(port)
		mdns, err := discovery.Advertise(cfg.Name, ip, num, iface)
		if err == nil {
			defer mdns.Shutdown()
		} else {
			fmt.Println("Discovery unavailable, use join --address", address)
		}
	} else {
		fmt.Println("Local only. Use --lan with a private IPv4 address to invite teammates.")
	}
	fmt.Println("Start from another terminal with pact run \"Implement the plan\". Ctrl+C stops hosting.")
	noWorker, _ := c.Flags().GetBool("no-worker")
	done := make(chan error, 1)
	fmt.Printf("Required checks: %q\n", in.Checks)
	if !noWorker {
		if e = codex.Probe(ctx); e != nil {
			fmt.Println("Local Codex worker unavailable:", e)
			noWorker = true
		}
	}
	if !noWorker {
		owner.mu.Lock()
		owner.disabled = false
		owner.mu.Unlock()
		if e = owner.announce(); e != nil {
			return e
		}
		go owner.monitor()
		go func() { done <- workLoop(ctx, h, "host", owner) }()
	}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			if !noWorker {
				<-done
			}
			return nil
		case err := <-done:
			return err
		case <-ticker.C:
			h.mu.Lock()
			if h.run.Expire(time.Now()) {
				h.save()
			}
			err := h.fatal
			h.mu.Unlock()
			if err != nil {
				return err
			}
		}
	}
}

func lanAddress(ip string) (string, error) {
	if ip == "off" || ip == "" && !term.IsTerminal(int(os.Stdin.Fd())) {
		return "", nil
	}
	if ip != "" {
		return ip, nil
	}
	var found []string
	devices, _ := net.Interfaces()
	for _, i := range devices {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagMulticast == 0 {
			continue
		}
		as, _ := i.Addrs()
		for _, a := range as {
			v, _, _ := net.ParseCIDR(a.String())
			if v.To4() != nil && v.IsPrivate() {
				fmt.Printf("%d. %s %v\n", len(found)+1, i.Name, v)
				found = append(found, v.String())
			}
		}
	}
	if len(found) == 0 {
		return "", nil
	}
	fmt.Print("Share on which network? Enter number or 0 for local only: ")
	var i int
	if _, e := fmt.Scanln(&i); e != nil || i < 0 || i > len(found) {
		return "", errors.New("invalid network selection")
	}
	if i == 0 {
		return "", nil
	}
	return found[i-1], nil
}
