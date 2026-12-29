package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vishalshetagar/pact/internal/agent/codex"
	"github.com/vishalshetagar/pact/internal/demo"
	"github.com/vishalshetagar/pact/internal/pairing"
)

func TestInstalledPipeline(t *testing.T) {
	if os.Getenv("PACT_TEST_CODEX") != "1" {
		t.Skip("requires local app-server and Go sandbox")
	}
	ctx, stop := context.WithTimeout(t.Context(), 2*time.Minute)
	defer stop()
	h := testHost(t)
	h.ctx = ctx
	h.cfg.Plan = "weather_test.go"
	h.agent = codex.Agent{}
	h.verify = checkSuite
	h.checks = [][]string{{"go", "test", "-count=1", "./..."}}
	var calls atomic.Int32
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || !strings.HasSuffix(r.URL.Path, "/responses") {
			http.NotFound(w, r)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		request := string(raw)
		answer := `{"complete":true,"summary":"verified weather project"}`
		var item map[string]any
		switch {
		case strings.Contains(request, "Plan the following project work"):
			answer = demo.Plan
		case strings.Contains(request, "write_file") && !strings.Contains(request, "function_call_output"):
			file, body := "units.go", "package weather\nfunc fahrenheit(c int)int{return c*9/5+32}\n"
			if strings.Contains(request, "Validate latitude") {
				file, body = "range.go", "package weather\nfunc validLat(v int)bool{return v>=-90&&v<=90}\n"
			}
			args, _ := json.Marshal(map[string]string{"path": file, "text": body})
			item = map[string]any{"type": "function_call", "call_id": "write-" + file, "id": "item1", "name": "write_file", "arguments": string(args)}
		}
		if item == nil {
			item = map[string]any{"type": "message", "role": "assistant", "id": "msg1", "content": []map[string]any{{"type": "output_text", "text": answer}}}
		}
		rid := fmt.Sprintf("resp-%d", calls.Add(1))
		w.Header().Set("Content-Type", "text/event-stream")
		for _, v := range []map[string]any{
			{"type": "response.created", "response": map[string]any{"id": rid, "status": "in_progress"}},
			{"type": "response.output_item.done", "output_index": 0, "item": item},
			{"type": "response.completed", "response": map[string]any{"id": rid, "status": "completed", "output": []map[string]any{item},
				"usage": map[string]any{"input_tokens": 80, "input_tokens_details": map[string]int{"cached_tokens": 30}, "output_tokens": 20, "output_tokens_details": map[string]int{"reasoning_tokens": 5}, "total_tokens": 100}}},
		} {
			b, _ := json.Marshal(v)
			fmt.Fprintf(w, "data: %s\n\n", b)
		}
	}))
	defer fixture.Close()
	dir := t.TempDir()
	t.Cleanup(func() {
		for range 120 {
			if os.RemoveAll(dir) == nil {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
	})
	t.Setenv("CODEX_HOME", dir)
	for _, key := range []string{"OPENAI_API_KEY", "CODEX_API_KEY", "OPENAI_BASE_URL", "CODEX_HOME_OVERRIDE"} {
		t.Setenv(key, "")
	}
	cfg := fmt.Sprintf("model_provider = \"fixture\"\nmodel = \"gpt-5.2\"\n[model_providers.fixture]\nname = \"Fixture\"\nbase_url = %q\nwire_api = \"responses\"\nrequires_openai_auth = false\n", fixture.URL+"/v1")
	must(t, os.WriteFile(filepath.Join(dir, "config.toml"), []byte(cfg), 0600))
	auth, e := pairing.Register(h.cfg.Name, []byte("test fixture"))
	must(t, e)
	cert, e := pairing.MakeIdentity()
	must(t, e)
	srv := &server{host: h, auth: &auth, stop: stop}
	listener, addr, e := srv.listen("127.0.0.1", cert, false)
	must(t, e)
	defer listener.Close()
	defer srv.disconnect()
	deviceCert, e := pairing.MakeIdentity()
	must(t, e)
	remote, e := deviceClient(ctx, endpoint{Addr: addr, Cert: cert.Certificate[0]}, deviceCert)
	must(t, e)
	defer remote.closeSocket()
	must(t, remote.enroll(h.cfg.Name, []byte("test fixture")))
	lead, e := controller(ctx, stop, h, nil, nil)
	must(t, e)
	defer lead.close()
	guest, e := controller(ctx, stop, nil, remote, nil)
	must(t, e)
	defer guest.close()
	must(t, lead.announce())
	must(t, guest.announce())
	finished := make(chan error, 2)
	go func() { finished <- workLoop(ctx, h, "host", lead) }()
	go func() { finished <- workLoop(ctx, remote, guest.device, guest) }()
	defer stop()
	_, e = h.start("Build weather example")
	must(t, e)
	for {
		r := h.status().Run
		if r.State == "blocked" {
			t.Fatalf("failed %s: %s / %+v", r.State, r.Detail, r.Evidence)
		}
		if r.State == "review" {
			if len(r.Evidence) != 1 || r.Evidence[0].Commit != r.Tip || r.Tasks[0].Owner == r.Tasks[1].Owner {
				t.Fatal("incorrect distributed result")
			}
			report := r.Report()
			if len(report.Attempts) != 4 || len(report.ByDevice) != 2 || report.Observed.Total != int64(calls.Load())*100 || report.Observed.Cached != int64(calls.Load())*30 {
				t.Fatalf("wrong thread usage: %+v", report)
			}
			t.Logf("%d provider requests, %d fixture tokens, combined tests passed on %.10s", calls.Load(), report.Observed.Total, r.Tip)
			break
		}
		select {
		case e := <-finished:
			t.Fatalf("worker stopped: %v", e)
		case <-time.After(100 * time.Millisecond):
		case <-ctx.Done():
			t.Fatal("pipeline timed out")
		}
	}
	stop()
	<-finished
	<-finished
}
