package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/vishalshetagar/pact/internal/project"
	"github.com/vishalshetagar/pact/internal/repository"
)

type runtimeTask struct {
	onUsage  func(project.Tokens)
	cursor   int64
	lastRead time.Time
	missing  string
	ctx      context.Context
	dir      string
	work     *project.Work
	device   Device
}

type toolInput struct {
	Topic     string `json:"topic,omitempty"`
	automatic bool
	Path      string `json:"path,omitempty"`
	Text      string `json:"text,omitempty"`
	To        string `json:"to,omitempty"`
	After     int64  `json:"after,omitempty"`
}

var projectTools = map[string]string{
	"get_task_context": "Get current pinned interfaces and recent team notes. Optional after retrieves a page of updates.",
	"report_progress":  "Update live status with current work and next handoff.",
	"notify_lead":      "Send the host a concise question or milestone.",
	"read_handoff":     "Read a direct prerequisite handoff by task ID in text.",
	"read_plan":        "Read up to 8000 bytes of the full plan at optional byte offset after.",
	"list_active_work": "List in-progress assignments.",
	"read_messages":    "Read new team messages since the last read. Set after to an explicit sequence to replay.",
	"send_message":     "Send project text to a task or worker ID in to. Omit to for broadcast.",
	"publish_contract": "Publish a versioned interface. Reuse a stable topic for revisions.",
	"record_decision":  "Share an architectural decision and rationale.",
	"report_blocker":   "Tell the team about an obstacle.",
	"save_checkpoint":  "Save scoped file edits and a handoff summary.",
}

func (rt *runtimeTask) tools() []fields {
	desc := map[string]string{"list_files": "List project files.", "read_file": "Read a project file. Optional after is a byte offset."}
	if rt.work != nil {
		for k, v := range projectTools {
			if !rt.work.Collaboration && (k == "notify_lead" || k == "report_progress") {
				continue
			}
			desc[k] = v
		}
		desc["run_check"] = "Run a locally authorized project check by name in text."
		if len(rt.work.Task.Paths) > 0 {
			desc["write_file"] = "Create or replace an assigned file with text."
			desc["delete_file"] = "Delete one assigned file."
		}
	}
	var result []fields
	for k, v := range desc {
		props := fields{}
		required := []string{}
		switch k {
		case "read_file", "write_file", "delete_file":
			required = append(required, "path")
			props["path"] = fields{"type": "string"}
		}
		switch k {
		case "list_files", "list_active_work", "delete_file":
		case "read_file", "read_messages", "get_task_context", "read_plan":
			props["after"] = fields{"type": "integer"}
		default:
			props["text"] = fields{"type": "string"}
			required = append(required, "text")
		}
		if k == "publish_contract" && rt.work.Collaboration {
			props["topic"] = fields{"type": "string"}
		}
		if k == "send_message" {
			props["to"] = fields{"type": "string"}
		}
		result = append(result, fields{"type": "function", "name": k, "description": v, "inputSchema": fields{"type": "object", "properties": props, "required": required, "additionalProperties": false}})
	}
	sort.Slice(result, func(i, j int) bool { return result[i]["name"].(string) < result[j]["name"].(string) })
	return result
}

func (rt *runtimeTask) dispatch(raw []byte) (any, error) {
	var req struct {
		Tool, CallID, SupportedResultFormat string
		Arguments                           toolInput
	}
	if e := json.Unmarshal(raw, &req); e != nil {
		return nil, e
	}
	if req.Tool == "read_messages" {
		var rawArgs struct{ Arguments map[string]json.RawMessage }
		if json.Unmarshal(raw, &rawArgs) == nil && rawArgs.Arguments["after"] == nil {
			req.Arguments.After = rt.cursor
		}
	}
	v, e := rt.use(req.Tool, req.CallID, req.Arguments)
	if e == nil && rt.device != nil && (req.Tool == "write_file" || req.Tool == "delete_file") {
		rt.save("Automatic checkpoint after " + req.Tool + " " + req.Arguments.Path)
	}
	if e == nil && rt.device != nil && rt.work != nil && rt.work.Collaboration && time.Since(rt.lastRead) > 12*time.Second {
		if updates, err := rt.inbox("read_messages", rt.cursor); err == nil && len(updates) > 0 {
			v = fields{"result": v, "team_updates": updates}
		}
	}
	if req.SupportedResultFormat == "structuredContent" {
		if e != nil {
			return fields{"success": false, "errorMessage": e.Error()}, nil
		}
		return fields{"success": true, "structuredContent": fields{"result": v}}, nil
	}
	text, _ := json.Marshal(v)
	if e != nil {
		text = []byte(e.Error())
	}
	return fields{"success": e == nil, "contentItems": []fields{{"type": "inputText", "text": string(text)}}}, nil
}

func (rt *runtimeTask) use(op, request string, a toolInput) (any, error) {
	if err := rt.ctx.Err(); err != nil {
		return nil, err
	}
	root, e := os.OpenRoot(rt.dir)
	if e != nil {
		return nil, e
	}
	defer root.Close()
	switch op {
	case "list_files":
		var names []string
		e = filepath.WalkDir(rt.dir, func(p string, d os.DirEntry, e error) error {
			if e != nil {
				return e
			}
			if !d.IsDir() {
				rel, _ := filepath.Rel(rt.dir, p)
				names = append(names, filepath.ToSlash(rel))
			}
			return nil
		})
		return names, e
	case "read_file", "write_file", "delete_file":
		if !project.SafePath(a.Path) || !filepath.IsLocal(a.Path) {
			return nil, errors.New("invalid project path")
		}
		if op == "read_file" {
			b, e := root.ReadFile(a.Path)
			if e != nil {
				return nil, e
			}
			if a.After < 0 || a.After > int64(len(b)) {
				return nil, errors.New("invalid offset")
			}
			return string(b[a.After:min(int64(len(b)), a.After+64000)]), nil
		}
		if rt.work == nil || !rt.work.Task.Allows(a.Path) {
			return nil, errors.New("file outside assigned paths")
		}
		if op == "delete_file" {
			return "deleted", root.Remove(a.Path)
		}
		if len(a.Text) > project.MaxBytes {
			return nil, errors.New("file too large")
		}
		if e = root.MkdirAll(filepath.Dir(a.Path), 0700); e != nil {
			return nil, e
		}
		return "written", root.WriteFile(a.Path, []byte(a.Text), 0600)
	}
	if rt.work == nil || rt.device == nil {
		return nil, errors.New("worker assignment required")
	}
	switch op {
	case "read_handoff":
		for _, line := range rt.work.Context {
			if strings.HasPrefix(line, a.Text+": ") {
				return line, nil
			}
		}
		return nil, errors.New("supply a direct prerequisite task ID")
	case "read_plan":
		return planPage(rt.work.Plan, a.After)
	case "read_messages", "get_task_context":
		return rt.inbox(op, a.After)
	case "run_check":
		return rt.check(a.Text)
	}
	if projectTools[op] == "" {
		return nil, errors.New("unknown tool")
	}
	req := project.Action{Topic: a.Topic, Automatic: a.automatic, Op: op, Text: a.Text, To: a.To, Request: request, After: a.After}
	if op == "save_checkpoint" {
		req.Patch, e = repository.ReadChanges(rt.dir, rt.work.Original(), rt.work.Task.Spec)
		if e != nil {
			return nil, e
		}
	}
	return rt.device.Send(rt.work, req)
}

func (rt *runtimeTask) approval(m rpcMessage) (any, error) {
	// The model has no native shell or filesystem tools. Never expand its sandbox.
	// Only bounded local check requests are grantable, through run_check.
	if m.Method == "item/permissions/requestApproval" {
		return fields{"permissions": fields{}, "scope": "turn"}, nil
	}
	return fields{"decision": "decline"}, nil
}

func (rt *runtimeTask) save(reason string) {
	if rt.work != nil {
		_, _ = rt.use("save_checkpoint", project.NewID(), toolInput{automatic: true, Text: strings.TrimSpace(fmt.Sprintf("%s on %s", reason, rt.work.Task.ID))})
	}
}
