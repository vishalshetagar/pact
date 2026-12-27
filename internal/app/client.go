package app

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/vishalshetagar/pact/internal/discovery"
	"github.com/vishalshetagar/pact/internal/pairing"
	"github.com/vishalshetagar/pact/internal/project"
	"github.com/vishalshetagar/pact/internal/transport"
)

type endpoint struct {
	Addr, Token string
	Cert        []byte
}

type client struct {
	ep         endpoint
	http       *http.Client
	ctx        context.Context
	device     tls.Certificate
	mu         sync.Mutex
	ws         *websocket.Conn
	rediscover string
}

func newClient(ctx context.Context, ep endpoint) (*client, error) {
	c, e := x509.ParseCertificate(ep.Cert)
	if e != nil {
		return nil, e
	}
	pool := x509.NewCertPool()
	pool.AddCert(c)
	tr := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, ServerName: pairing.DNSName, MinVersion: tls.VersionTLS13}}
	if strings.HasPrefix(ep.Addr, "ipc:") {
		addr := strings.TrimPrefix(ep.Addr, "ipc:")
		tr.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) { return transport.DialLocal(ctx, addr) }
		ep.Addr = "localhost"
	}
	return &client{ep: ep, http: &http.Client{Transport: tr, Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, ctx: ctx}, nil
}

// Collect the candidate leaf from a deliberately untrusted handshake. The
// enrollment exchange binds it to both device keys before persisting a pin.
func probe(addr string) ([]byte, error) {
	host, _, e := net.SplitHostPort(addr)
	ip := net.ParseIP(host)
	if e != nil || ip == nil || (!ip.IsPrivate() && !ip.IsLoopback()) {
		return nil, errors.New("expected a private IP:PORT")
	}
	conn, e := tls.DialWithDialer(&net.Dialer{Timeout: 5 * time.Second}, "tcp", addr, &tls.Config{
		MinVersion: tls.VersionTLS13, RootCAs: x509.NewCertPool(), ServerName: pairing.DNSName,
	})
	if e == nil {
		conn.Close()
		return nil, errors.New("unexpected trust during discovery")
	}
	var verify *tls.CertificateVerificationError
	if !errors.As(e, &verify) || len(verify.UnverifiedCertificates) != 1 {
		return nil, e
	}
	return verify.UnverifiedCertificates[0].Raw, nil
}

func (c *client) call(route string, input, out any) error {
	if len(c.device.Certificate) > 0 {
		return c.rpc(route, input, out)
	}
	data, e := json.Marshal(input)
	if e != nil {
		return e
	}
	req, e := http.NewRequestWithContext(c.ctx, "POST", "https://"+c.ep.Addr+"/v1/"+route, bytes.NewReader(data))
	if e != nil {
		return e
	}
	req.Header.Set("Content-Type", "application/json")
	if c.ep.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.ep.Token)
	}
	res, e := c.http.Do(req)
	if e != nil {
		return e
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		b, _ := io.ReadAll(io.LimitReader(res.Body, 1024))
		return fmt.Errorf("host: %q", strings.TrimSpace(string(b)))
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(res.Body, 2*project.MaxBytes)).Decode(out)
}

func (c *client) poll(_ string) (*project.Work, error) {
	var w *project.Work
	e := c.call("poll", nil, &w)
	return w, e
}

func (c *client) beat(_, key, tok string) error {
	return c.call("beat", project.Result{ID: key, Token: tok}, nil)
}

func (c *client) submit(_ string, v project.Result) error { return c.call("submit", v, nil) }

func deviceClient(ctx context.Context, ep endpoint, device tls.Certificate) (*client, error) {
	c, e := newClient(ctx, ep)
	if e != nil {
		return nil, e
	}
	c.device = device
	tr := c.http.Transport.(*http.Transport)
	tr.TLSClientConfig.Certificates = []tls.Certificate{device}
	c.http.Timeout = 0
	return c, nil
}

func (c *client) closeSocket() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ws != nil {
		c.ws.CloseNow()
		c.ws = nil
	}
}

func (c *client) rpc(route string, in, out any) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	b, e := json.Marshal(in)
	if e != nil {
		return e
	}
	p := transport.Packet{V: 2, ID: project.NewID(), Kind: route, Payload: b}
	ctx, stop := context.WithTimeout(c.ctx, 20*time.Second)
	defer stop()
	if c.ws == nil {
		c.ws, e = c.dial(ctx, "session")
		if e != nil {
			return e
		}
		c.ws.SetReadLimit(transport.ChunkSize)
	}
	var reply transport.Packet
	if e = transport.SendPacket(ctx, c.ws, p); e == nil {
		reply, e = transport.ReadPacket(ctx, c.ws)
	}
	if e != nil || reply.ID != p.ID || reply.Kind != route {
		c.ws.CloseNow()
		c.ws = nil
		if e != nil {
			return e
		}
		return errors.New("unmatched reply")
	}
	if reply.Error != "" {
		return errors.New(reply.Error)
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(reply.Payload, out)
}

func (c *client) reconnect() bool {
	if c.rediscover == "" || c.ctx.Err() != nil {
		return false
	}
	fmt.Println("Host connection lost. Reconnecting to the pinned workstation…")
	for delay := time.Second; c.ctx.Err() == nil; delay = min(delay*2, 12*time.Second) {
		select {
		case <-c.ctx.Done():
			return false
		case <-time.After(delay):
		}
		c.mu.Lock()
		if c.ws != nil {
			c.ws.CloseNow()
			c.ws = nil
		}
		if addr, e := discovery.Resolve(c.ctx, c.rediscover); e == nil {
			c.ep.Addr = addr
		}
		c.mu.Unlock()
		if e := c.call("status", nil, nil); e == nil {
			fmt.Println("Reconnected.")
			return true
		} else if strings.Contains(e.Error(), "403") {
			return false
		}
	}
	return false
}
