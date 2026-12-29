package app

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"time"

	"github.com/coder/websocket"

	"github.com/vishalshetagar/pact/internal/pairing"
	"github.com/vishalshetagar/pact/internal/project"
	"github.com/vishalshetagar/pact/internal/transport"
)

func (s *server) session(ctx context.Context, ws *websocket.Conn, cert []byte) {
	key := pairing.DeviceID(cert)
	s.mu.Lock()
	if !s.accepted(cert) {
		s.mu.Unlock()
		return
	}
	if old := s.live[key]; old != nil {
		old.CloseNow()
	}
	s.live[key] = ws
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		if s.live[key] == ws {
			delete(s.live, key)
		}
		s.mu.Unlock()
	}()
	ws.SetReadLimit(transport.ChunkSize)
	for {
		timeout, stop := context.WithTimeout(ctx, 65*time.Second)
		req, err := transport.ReadPacket(timeout, ws)
		stop()
		if err != nil {
			return
		}
		s.mu.Lock()
		active := s.live[key] == ws
		s.mu.Unlock()
		if !active {
			return
		}
		result, err := s.workerRequest(key, req)
		res := transport.Packet{V: 2, ID: req.ID, Kind: req.Kind}
		if err != nil {
			res.Error = err.Error()
		} else {
			res.Payload, err = json.Marshal(result)
			if err != nil {
				return
			}
		}
		timeout, stop = context.WithTimeout(ctx, 20*time.Second)
		err = transport.SendPacket(timeout, ws, res)
		stop()
		if err != nil || req.Kind == "leave" {
			return
		}
	}
}

func (s *server) workerRequest(worker string, p transport.Packet) (any, error) {
	var v project.Result
	switch p.Kind {
	case "info":
		goChecks := false
		for _, c := range s.host.checks {
			if slices.Equal(c, []string{"go", "test", "-count=1", "./..."}) {
				goChecks = true
			}
		}
		return map[string]any{"goChecks": goChecks, "name": s.host.cfg.Name, "project": filepath.Base(s.host.repo.Dir), "history": s.host.shareHistory}, nil
	case "poll":
		return s.host.poll(worker)
	case "beat", "submit":
		if e := json.Unmarshal(p.Payload, &v); e != nil {
			return nil, e
		}
		if p.Kind == "beat" {
			return nil, s.host.beat(worker, v.ID, v.Token)
		}
		return nil, s.host.submit(worker, v)
	case "activity":
		return s.host.activity()
	case "status":
		return s.host.status(), nil
	case "message", "inbox":
		var m project.Message
		if e := json.Unmarshal(p.Payload, &m); e != nil {
			return nil, e
		}
		return s.host.channel(worker, p.Kind, m)
	case "tool":
		var req project.Action
		if e := json.Unmarshal(p.Payload, &req); e != nil {
			return nil, e
		}
		return s.host.action(worker, req)
	case "presence":
		var update project.Presence
		if e := json.Unmarshal(p.Payload, &update); e != nil {
			return nil, e
		}
		return nil, s.host.presence(worker, update)
	case "leave":
		s.host.depart(worker)
		_, e := s.host.store.Exec("DELETE FROM members WHERE id=? AND revoked=0", worker)
		return nil, e
	}
	return nil, fmt.Errorf("unknown worker request %q", p.Kind)
}

func (s *server) disconnect() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, c := range s.live {
		c.CloseNow()
		delete(s.live, k)
	}
}
