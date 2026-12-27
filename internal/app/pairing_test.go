package app

import (
	"context"
	"testing"

	"github.com/vishalshetagar/pact/internal/pairing"
	"github.com/vishalshetagar/pact/internal/project"
)

func TestAuthenticatedWorkflow(t *testing.T) {
	h := testHost(t)
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	authRecord, e := pairing.Register(h.cfg.Name, []byte("correct horse"))
	must(t, e)
	srv := &server{host: h, auth: &authRecord, admin: project.NewID(), stop: stop}
	crt, e := pairing.MakeIdentity()
	must(t, e)
	lan, addr, e := srv.listen("127.0.0.1", crt, false)
	must(t, e)
	defer lan.Close()
	local, controlAddr, e := srv.listen("127.0.0.1", crt, true)
	must(t, e)
	defer local.Close()
	der, e := probe(addr)
	must(t, e)
	if pairing.Fingerprint(der) != pairing.Fingerprint(crt.Certificate[0]) {
		t.Fatal("fingerprint mismatch")
	}
	wrong, e := pairing.MakeIdentity()
	must(t, e)
	bad, e := newClient(ctx, endpoint{Addr: addr, Cert: wrong.Certificate[0]})
	must(t, e)
	if _, e = bad.poll(""); e == nil {
		t.Fatal("accepted different certificate")
	}
	owner, e := newClient(ctx, endpoint{controlAddr, srv.admin, der})
	must(t, e)
	join := func() *client {
		device, err := pairing.MakeIdentity()
		must(t, err)
		c, err := deviceClient(ctx, endpoint{Addr: addr, Cert: der}, device)
		must(t, err)
		if _, err = c.poll(""); err == nil {
			t.Fatal("anonymous assignment")
		}
		if err = c.enroll(h.cfg.Name, []byte("incorrect")); err == nil {
			t.Fatal("bad password accepted")
		}
		must(t, c.enroll(h.cfg.Name, []byte("correct horse")))
		if c.call("run", "unauthorized", nil) == nil || c.call("stop", nil, nil) == nil {
			t.Fatal("remote owner control")
		}
		return c
	}
	a, b := join(), join()
	var key string
	must(t, owner.call("run", "Implement the plan", &key))
	waitPlan(t, h)
	if owner.call("run", "duplicate", nil) == nil {
		t.Fatal("second concurrent run")
	}
	w, e := a.poll("")
	must(t, e)
	v, e := b.poll("")
	must(t, e)
	if w == nil || v == nil || w.Task.ID == v.Task.ID {
		t.Fatal("expected two assignments")
	}
	must(t, a.beat("", w.Task.ID, w.Task.Token))
	if b.beat("", w.Task.ID, w.Task.Token) == nil {
		t.Fatal("wrong worker extended lease")
	}
	var st project.Status
	must(t, owner.call("status", nil, &st))
	if st.Run.ID != key || st.Run.Tasks[0].Token != "" {
		t.Fatal("bad status")
	}
	for i, x := range []*project.Work{w, v} {
		content := []byte("package weather\n")
		res := project.Result{ID: x.Task.ID, Token: x.Task.Token, Summary: "interface ready", Changes: project.Changes{x.Task.Paths[0]: &content}}
		if i == 0 && b.submit("", res) == nil {
			t.Fatal("impersonated worker")
		}
		c := []*client{a, b}[i]
		must(t, c.submit("", res))
		must(t, c.submit("", res))
	}
	check, e := a.poll("")
	must(t, e)
	if check == nil || len(check.Context) != 2 || len(check.Files["units.go"]) == 0 || len(check.Files["range.go"]) == 0 {
		t.Fatal("missing integrated snapshot")
	}
	must(t, a.submit("", project.Result{ID: check.Task.ID, Token: check.Task.Token, Summary: "checked"}))
	r, e := h.store.Latest()
	must(t, e)
	if r.State != "review" || r.Tip == r.Base {
		t.Fatal(r)
	}
	base, e := h.repo.Base(ctx)
	must(t, e)
	if base != r.Base {
		t.Fatal("dirty user branch")
	}
	must(t, srv.revoke(pairing.DeviceID(b.device.Certificate[0])))
	if _, e = b.poll(""); e == nil {
		t.Fatal("revoked device active")
	}
	must(t, a.call("leave", nil, nil))
	if _, e = a.poll(""); e == nil {
		t.Fatal("session survived leave")
	}
}
