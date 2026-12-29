package app

import (
	"context"
	"crypto/subtle"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/vishalshetagar/pact/internal/pairing"
	"github.com/vishalshetagar/pact/internal/project"
	"github.com/vishalshetagar/pact/internal/transport"
)

type intervention struct{ ID, Target string }

type server struct {
	host     *Host
	admin    string
	stop     context.CancelFunc
	mu       sync.Mutex
	auth     *pairing.Enrollment
	cert     []byte
	live     map[string]*websocket.Conn
	closed   bool
	failures int
	window   time.Time
	owner    *deviceControl
}

func (s *server) serve(local bool) http.Handler {
	if !local {
		return http.HandlerFunc(s.lan)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" {
			http.Error(w, "expected JSON POST", 400)
			return
		}
		route := strings.TrimPrefix(r.URL.Path, "/v1/")
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		var result any
		var e error
		parse := func(v any) bool {
			limit := int64(16384)
			if route == "submit" {
				limit = 2 * project.MaxBytes
			}
			dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
			dec.DisallowUnknownFields()
			if err := dec.Decode(v); err != nil {
				http.Error(w, "invalid request", 400)
				return false
			}
			return true
		}
		if token == "" || subtle.ConstantTimeCompare([]byte(token), []byte(s.admin)) != 1 {
			http.Error(w, "forbidden", 403)
			return
		}
		if s.host == nil && !workerControl(route) {
			http.Error(w, "host only", 403)
			return
		}
		switch route {
		case "refresh", "pause", "resume", "leave", "approvals", "approve", "reject":
			var arg string
			if !parse(&arg) {
				return
			}
			if s.owner == nil {
				e = errors.New("no local worker")
			} else {
				result, e = s.owner.control(route, arg)
			}
		case "retry", "recover", "reassign", "credit":
			var v intervention
			if !parse(&v) {
				return
			}
			if route == "credit" {
				e = s.host.credit(v.ID, v.Target)
			} else {
				if route != "reassign" {
					v = intervention{}
				}
				e = s.host.resumeRun(route, v.ID, v.Target)
			}
		case "message", "inbox":
			var m project.Message
			if !parse(&m) {
				return
			}
			if s.host == nil {
				e = s.owner.remote.call(route, m, &result)
			} else {
				result, e = s.host.channel("host", route, m)
			}
		case "revoke":
			var who string
			if !parse(&who) {
				return
			}
			e = s.revoke(who)
		case "enrollment":
			var value string
			if !parse(&value) {
				return
			}
			if value != "open" && value != "closed" {
				e = errors.New("use open or closed")
			} else {
				s.mu.Lock()
				s.closed = value == "closed"
				e = s.host.store.Put("closed", s.closed)
				s.mu.Unlock()
			}
		case "activity":
			if s.host == nil {
				var activity project.Activity
				e = s.owner.remote.call("activity", nil, &activity)
				result = activity
			} else {
				result, e = s.host.activity()
			}
		case "status":
			if s.host == nil {
				var st project.Status
				e = s.owner.remote.call("status", nil, &st)
				result = st
			} else {
				result = s.host.status()
			}
		case "start":
			var v struct{ Goal, Request string }
			if !parse(&v) {
				return
			}
			result, e = s.host.request(v.Goal, v.Request)
		case "history":
			var after int64
			if !parse(&after) {
				return
			}
			result, e = s.host.channel("host", "history", project.Message{After: after})
		case "run", "cancel":
			var arg string
			if !parse(&arg) {
				return
			}
			if route == "run" {
				result, e = s.host.start(arg)
			} else {
				e = s.host.cancelRun(arg)
			}
		case "stop":
			// Acknowledge the control request before starting shutdown.
			w.WriteHeader(http.StatusOK)
			_ = http.NewResponseController(w).Flush()
			s.stop()
			return
		default:
			http.NotFound(w, r)
			return
		}
		if e != nil {
			http.Error(w, e.Error(), 409)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(result)
	})
}

func (s *server) listen(ip string, crt tls.Certificate, local bool) (*http.Server, string, error) {
	var l net.Listener
	var e error
	if ip == "ipc" && local {
		l, e = transport.ListenLocal()
	} else {
		l, e = net.Listen("tcp4", net.JoinHostPort(ip, "0"))
	}
	if e != nil {
		return nil, "", e
	}
	srv := &http.Server{ErrorLog: log.New(io.Discard, "", 0), Handler: s.serve(local), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 25 * time.Second, WriteTimeout: 40 * time.Second, IdleTimeout: 45 * time.Second, MaxHeaderBytes: 8192}
	policy := &tls.Config{Certificates: []tls.Certificate{crt}, MinVersion: tls.VersionTLS13}
	if !local {
		policy.ClientAuth = tls.RequireAnyClientCert
		s.cert = crt.Certificate[0]
		s.live = map[string]*websocket.Conn{}
	}
	conn := tls.NewListener(l, policy)
	go func() {
		if err := srv.Serve(conn); err != nil && !errors.Is(err, http.ErrServerClosed) {
			fmt.Println("listener:", err)
			s.stop()
		}
	}()
	addr := l.Addr().String()
	if ip == "ipc" {
		addr = "ipc:" + addr
	}
	return srv, addr, nil
}
