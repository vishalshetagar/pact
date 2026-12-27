package app

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/bytemare/opaque"
	"github.com/coder/websocket"

	"github.com/vishalshetagar/pact/internal/pairing"
	"github.com/vishalshetagar/pact/internal/transport"
)

func (s *server) pair(ctx context.Context, ws *websocket.Conn, device []byte) error {
	s.mu.Lock()
	if time.Since(s.window) > time.Minute {
		s.window = time.Now()
		s.failures = 0
	}
	if s.closed || s.failures >= 12 || s.auth == nil {
		s.mu.Unlock()
		return pairing.ErrAuth
	}
	s.failures++
	auth := s.auth
	s.mu.Unlock()
	cfg := pairing.Binding(s.cert, device)
	km, e := cfg.DecodeServerKeyMaterial(auth.Material)
	if e != nil {
		return e
	}
	server, e := cfg.Server()
	if e != nil {
		return e
	}
	if e = server.SetKeyMaterial(km); e != nil {
		return e
	}
	record, e := server.Deserialize.RegistrationRecord(auth.Record)
	if e != nil {
		return e
	}
	b, e := transport.RecvBytes(ctx, ws)
	if e != nil {
		return e
	}
	one, e := server.Deserialize.KE1(b)
	if e != nil {
		return e
	}
	two, state, e := server.GenerateKE2(one, &opaque.ClientRecord{CredentialIdentifier: auth.ID, ClientIdentity: []byte("member"), RegistrationRecord: record})
	if e != nil {
		return e
	}
	if e = transport.SendBytes(ctx, ws, two.Serialize()); e != nil {
		return e
	}
	b, e = transport.RecvBytes(ctx, ws)
	if e != nil {
		return e
	}
	three, e := server.Deserialize.KE3(b)
	if e != nil {
		return e
	}
	if e = server.LoginFinish(three, state.ClientMAC); e != nil {
		return pairing.ErrAuth
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || auth != s.auth {
		return pairing.ErrAuth
	}
	key := pairing.DeviceID(device)
	_, e = s.host.store.Exec("INSERT INTO members(id,cert) VALUES(?,?) ON CONFLICT(id) DO NOTHING", key, device)
	if e != nil || !s.accepted(device) {
		return pairing.ErrAuth
	}
	if s.failures > 0 {
		s.failures--
	}
	return transport.SendBytes(ctx, ws, []byte(key))
}

func (s *server) accepted(cert []byte) bool {
	var saved []byte
	return s.host.store.QueryRow("SELECT cert FROM members WHERE id=? AND revoked=0", pairing.DeviceID(cert)).Scan(&saved) == nil && bytes.Equal(saved, cert)
}

func (s *server) revoke(who string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, e := s.host.store.Exec("UPDATE members SET revoked=1 WHERE id=?", who)
	if e != nil {
		return e
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return errors.New("unknown worker")
	}
	if c := s.live[who]; c != nil {
		delete(s.live, who)
		c.CloseNow()
	}
	s.host.depart(who)
	return nil
}

func (s *server) lan(w http.ResponseWriter, r *http.Request) {
	if r.TLS == nil || len(r.TLS.PeerCertificates) != 1 || r.Header.Get("Origin") != "" {
		http.Error(w, "device certificate required", 403)
		return
	}
	device := r.TLS.PeerCertificates[0].Raw
	if r.URL.Path != "/v2/pair" && (r.URL.Path != "/v2/session" || !s.accepted(device)) {
		http.Error(w, "membership required", 403)
		return
	}
	ws, e := websocket.Accept(w, r, nil)
	if e != nil {
		return
	}
	defer ws.CloseNow()
	if r.URL.Path == "/v2/pair" {
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		ws.SetReadLimit(4096)
		if s.pair(ctx, ws, device) == nil {
			ws.Close(websocket.StatusNormalClosure, "enrolled")
		}
		return
	}
	s.session(r.Context(), ws, device)
}

func (c *client) dial(ctx context.Context, path string) (*websocket.Conn, error) {
	ws, _, err := websocket.Dial(ctx, "wss://"+c.ep.Addr+"/v2/"+path, &websocket.DialOptions{HTTPClient: c.http})
	return ws, err
}

func (c *client) enroll(name string, pw []byte) error {
	ctx, cancel := context.WithTimeout(c.ctx, 20*time.Second)
	defer cancel()
	ws, e := c.dial(ctx, "pair")
	if e != nil {
		return e
	}
	defer ws.CloseNow()
	ws.SetReadLimit(4096)
	client, e := pairing.Binding(c.ep.Cert, c.device.Certificate[0]).Client()
	if e != nil {
		return e
	}
	one, e := client.GenerateKE1(pw)
	if e != nil {
		return e
	}
	if e = transport.SendBytes(ctx, ws, one.Serialize()); e != nil {
		return e
	}
	b, e := transport.RecvBytes(ctx, ws)
	if e != nil {
		return pairing.ErrAuth
	}
	two, e := client.Deserialize.KE2(b)
	if e != nil {
		return pairing.ErrAuth
	}
	three, _, _, e := client.GenerateKE3(two, []byte("member"), []byte(name))
	if e != nil {
		return pairing.ErrAuth
	}
	if e = transport.SendBytes(ctx, ws, three.Serialize()); e != nil {
		return e
	}
	b, e = transport.RecvBytes(ctx, ws)
	if e != nil || string(b) != pairing.DeviceID(c.device.Certificate[0]) {
		return pairing.ErrAuth
	}
	return nil
}
