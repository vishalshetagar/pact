package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/vishalshetagar/pact/internal/project"
	"github.com/vishalshetagar/pact/internal/repository"
)

type checkpoint struct {
	Base    string
	Changes project.Changes
}

// Queries for workers always run under h.mu and stay within the current run.
// History is the lead's persistent audit view. Inbox omits checkpoint noise.
func (h *Host) readNotes(who, task string, after int64) ([]project.Note, error) {
	return h.notes(who, task, after, false)
}

func (h *Host) notes(who, task string, after int64, audit bool) ([]project.Note, error) {
	query := `SELECT seq,run,task,author,kind,recipient,body FROM history
	WHERE seq>? AND (recipient='' OR recipient=? OR author=? OR (recipient IN (?,?) AND run=?))`
	// Pre-1.1 task messages used bare IDs. Never interpret a device's
	// personal inbox as a task address, including a task named "host".
	legacy := task
	if _, device := h.workers[task]; device || task == "host" {
		legacy = ""
	}
	args := []any{after, who, who, "task:" + task, legacy, h.run.ID}
	if !audit {
		query += " AND run=? AND kind NOT IN ('save_checkpoint','handoff')"
		args = append(args, h.run.ID)
	}
	if after < 0 {
		query += " ORDER BY seq DESC LIMIT 16"
	} else {
		query += " ORDER BY seq ASC LIMIT 60"
	}
	out, err := h.queryNotes(query, args...)
	if after < 0 {
		slices.Reverse(out)
	}
	return out, err
}

func (h *Host) queryNotes(query string, args ...any) ([]project.Note, error) {
	rows, e := h.store.Query(query, args...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []project.Note{}
	for rows.Next() {
		var n project.Note
		if e = rows.Scan(&n.Sequence, &n.Run, &n.Task, &n.Author, &n.Kind, &n.Recipient, &n.Body); e != nil {
			return nil, e
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// Each publisher owns a separate interface per topic. Keep the current version
// even when hundreds of later messages have filled the recent history window.
func (h *Host) briefing(who, task string) ([]project.Note, error) {
	recent, e := h.notes(who, task, -1, false)
	if e != nil {
		return nil, e
	}
	current, e := h.contracts()
	if e != nil {
		return nil, e
	}
	// A busy broadcast channel must not crowd out the task's own questions.
	directed, e := h.queryNotes(`SELECT seq,run,task,author,kind,recipient,body FROM history
		WHERE run=? AND recipient IN (?,?) ORDER BY seq DESC LIMIT 8`, h.run.ID, who, "task:"+task)
	if e != nil {
		return nil, e
	}
	seen := map[int64]bool{}
	for _, n := range append(recent, directed...) {
		if n.Kind != "publish_contract" && !seen[n.Sequence] {
			current = append(current, n)
			seen[n.Sequence] = true
		}
	}
	slices.SortFunc(current, func(a, b project.Note) int { return int(a.Sequence - b.Sequence) })
	return current, nil
}

func (h *Host) contracts() ([]project.Note, error) {
	return h.queryNotes(`SELECT seq,run,task,author,kind,recipient,body FROM history WHERE seq IN (
	 SELECT max(seq) FROM history WHERE run=? AND kind='publish_contract' AND recipient=''
	 GROUP BY task, CASE WHEN substr(body,1,1)='[' THEN substr(body,1,instr(body,']')) ELSE '' END) ORDER BY seq`, h.run.ID)
}

func (h *Host) contractRevision() (int64, error) {
	var seq int64
	err := h.store.QueryRow("SELECT coalesce(max(seq),0) FROM history WHERE kind='publish_contract' AND run=?", h.run.ID).Scan(&seq)
	return seq, err
}

func (h *Host) action(who string, a project.Action) (any, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	t := h.match(who, a.ID, a.Token)
	if t == nil {
		return nil, errors.New("expired assignment")
	}
	if len(a.Text) > 4096 || len(a.Request) > 128 || len(a.To) > 80 {
		return nil, errors.New("message too long")
	}
	switch a.Op {
	case "usage":
		if h.run.Record(project.Sample{Task: t.ID, Device: who, Attempt: t.Attempt, Tokens: a.Usage}) {
			return "recorded", h.save()
		}
		return "unchanged", nil
	case "read_messages", "get_task_context":
		if a.After < 0 {
			return nil, errors.New("invalid cursor")
		}
		var notes []project.Note
		var e error
		if a.Op == "get_task_context" && a.After == 0 {
			notes, e = h.briefing(who, t.ID)
		} else {
			notes, e = h.readNotes(who, t.ID, a.After)
		}
		if e != nil {
			return nil, e
		}
		for _, n := range notes {
			if n.Kind == "publish_contract" && n.Run == h.run.ID {
				t.Revision = max(t.Revision, n.Sequence)
			}
		}
		return notes, e
	case "list_active_work":
		var list []string
		for _, u := range h.run.Tasks {
			if u.State == "running" {
				list = append(list, fmt.Sprintf("%s on %s: %s | owns %q | edited %q | %s", u.ID, u.Owner, u.Goal, u.Paths, u.ChangedFiles, u.Progress))
			}
		}
		return list, nil
	case "progress", "report_progress":
		t.Progress = project.CleanText(a.Text)
		return "ok", h.save()
	case "save_checkpoint":
		if strings.TrimSpace(a.Text) == "" {
			return nil, errors.New("checkpoint needs a handoff summary")
		}
		for k := range a.Patch {
			if !project.SafePath(k) || !t.Allows(k) {
				return nil, errors.New("checkpoint outside assignment")
			}
		}
		data, e := json.Marshal(a.Patch)
		if e != nil || len(data) > project.MaxBytes {
			return nil, errors.New("checkpoint too large")
		}
		if e = h.store.Put("checkpoint/"+h.run.ID+"/"+t.ID, checkpoint{t.Input, a.Patch}); e != nil {
			return nil, e
		}
		t.ChangedFiles = nil
		for path := range a.Patch {
			t.ChangedFiles = append(t.ChangedFiles, path)
		}
		slices.Sort(t.ChangedFiles)
		if a.Automatic && !strings.HasPrefix(t.Checkpoint, "Automatic checkpoint") && t.Checkpoint != "" {
			return "saved", h.save()
		}
		t.Checkpoint = project.CleanText(a.Text)
		if a.Automatic {
			return "saved", h.save()
		}
	case "send_message", "report_blocker", "record_decision", "publish_contract", "notify_lead":
	default:
		return nil, errors.New("unsupported project tool")
	}
	if strings.TrimSpace(a.Text) == "" {
		return nil, errors.New("supply project text")
	}
	if a.Op != "send_message" {
		a.To = ""
	}
	if a.Op == "notify_lead" {
		a.To = "host"
	}
	if a.Op == "report_blocker" {
		t.Progress = "Blocked: " + project.CleanText(a.Text)
	}
	to, ok := h.recipient(a.To)
	if !ok {
		return nil, errors.New("unknown task or device")
	}
	if a.Request == "" {
		a.Request = project.NewID()
	}
	if a.Op == "publish_contract" {
		if a.Topic != "" && (len(a.Topic) > 48 || !project.SafePath(a.Topic) || strings.ContainsAny(a.Topic, "[] /")) {
			return nil, errors.New("use a short interface topic")
		}
		prefix := ""
		if a.Topic != "" {
			prefix = "[" + a.Topic + "] "
		}
		a.Text = prefix + a.Text
		var prior string
		err := h.store.QueryRow("SELECT body FROM history WHERE run=? AND task=? AND kind=? AND CASE WHEN substr(body,1,1)='[' THEN substr(body,1,instr(body,']')) ELSE '' END=? ORDER BY seq DESC LIMIT 1", h.run.ID, t.ID, a.Op, strings.TrimSpace(prefix)).Scan(&prior)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		if prior == project.CleanText(a.Text) {
			return "already published", nil
		}
	}
	previous, e := h.contractRevision()
	if e != nil {
		return nil, e
	}
	res, e := h.store.Exec("INSERT OR IGNORE INTO history(run,task,author,kind,recipient,body,msgid) VALUES(?,?,?,?,?,?,?)", h.run.ID, t.ID, who, a.Op, to, project.CleanText(a.Text), h.run.ID+"/"+t.Token+"/"+a.Request)
	if e != nil {
		return nil, e
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return "already recorded", nil
	}
	if a.Op == "publish_contract" && t.Revision >= previous {
		t.Revision, e = res.LastInsertId()
		if e != nil {
			return nil, e
		}
	}
	h.run.Log("%s %s by %s", t.ID, a.Op, who)
	return "recorded", h.save()
}

func (h *Host) prepareWork(ctx context.Context, w *project.Work, previous string) error {
	files, err := h.archives.Load(ctx, h.repo, w.Task.Input)
	if err != nil {
		return err
	}
	w.Files = files
	if h.shareHistory {
		var e error
		w.Bundle, w.BundleBase, e = h.repo.Bundle(ctx, w.Task.Input, previous)
		if e != nil {
			return e
		}
	}
	if w.Task.Checkpoint == "" {
		return nil
	}
	var cp checkpoint
	if err := h.store.Get("checkpoint/"+w.RunID+"/"+w.Task.ID, &cp); err != nil {
		return err
	}
	old, e := h.archives.Load(ctx, h.repo, cp.Base)
	if e != nil {
		return e
	}
	candidate := project.Snapshot{}
	for k, v := range w.Files {
		candidate[k] = v
	}
	for k, v := range cp.Changes {
		before, bok := old[k]
		now, nok := w.Files[k]
		if !w.Task.Allows(k) || bok != nok || string(before) != string(now) {
			w.Task.Checkpoint = "Skipped stale checkpoint"
			return nil
		}
		if v == nil {
			delete(candidate, k)
		} else {
			candidate[k] = *v
		}
	}
	if err := repository.ValidateFiles(candidate); err != nil {
		return err
	}
	w.BaseFiles = w.Files
	w.Files = candidate
	return nil
}
