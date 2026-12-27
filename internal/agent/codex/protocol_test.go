package codex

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

	"github.com/vishalshetagar/pact/internal/project"
)

// Exercise the actual local CLI, including dynamic tool routing, with no live
// inference. The only configured model is a deterministic loopback fixture.
func TestCodexLocalProvider(t *testing.T) {
	if os.Getenv("PACT_TEST_CODEX") != "1" {
		t.Skip("requires the installed Codex CLI")
	}
	var requests atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || !strings.HasSuffix(r.URL.Path, "/responses") {
			http.NotFound(w, r)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		n := requests.Add(1)
		if !strings.Contains(string(raw), "write_file") {
			t.Error("worker tool unavailable")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		event := func(v fields) { b, _ := json.Marshal(v); fmt.Fprintf(w, "data: %s\n\n", b) }
		event(fields{"type": "response.created", "response": fields{"id": "resp-1", "status": "in_progress"}})
		var item fields
		if n == 1 {
			item = fields{"type": "function_call", "call_id": "call1", "id": "item1", "name": "write_file", "arguments": `{"path":"units.go","text":"package weather\n"}`}
		} else {
			item = fields{"type": "message", "role": "assistant", "id": "msg1", "content": []fields{{"type": "output_text", "text": `{"complete":true,"summary":"Created units.go"}`}}}
		}
		event(fields{"type": "response.output_item.done", "output_index": 0, "item": item})
		event(fields{"type": "response.completed", "response": fields{"id": "resp-1", "status": "completed", "output": []fields{item}}})
	}))
	defer provider.Close()
	dir := t.TempDir()
	// Give Windows time to release handles owned by the npm launcher.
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
	cfg := fmt.Sprintf("model_provider = \"fixture\"\nmodel = \"gpt-5.2\"\n[model_providers.fixture]\nname = \"Fixture\"\nbase_url = %q\nwire_api = \"responses\"\nrequires_openai_auth = false\n", provider.URL+"/v1")
	must(t, os.WriteFile(filepath.Join(dir, "config.toml"), []byte(cfg), 0600))
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Second)
	defer cancel()
	changes, _, e := (Agent{}).Execute(ctx, project.Work{Task: project.Task{Spec: project.Spec{ID: "units", Goal: "create units.go", Paths: []string{"units.go"}}}, Files: project.Snapshot{}})
	if e != nil {
		t.Fatalf("after %d local requests: %v", requests.Load(), e)
	}
	if requests.Load() != 2 || changes["units.go"] == nil {
		t.Fatalf("unexpected edit: %v", changes)
	}
}
