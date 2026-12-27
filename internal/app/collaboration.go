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

func (h *Host) readNotes(who, task string, after int64) ([]project.Note, error) {
	query := `SELECT seq,run,task,author,kind,recipient,body FROM history
 WHERE seq>? AND (recipient='' OR recipient=? OR author=? OR (recipient=? AND run=(SELECT id FROM runs ORDER BY rowid DESC LIMIT 1))) ORDER BY seq ASC LIMIT 60`
	if after < 0 {
		query = strings.Replace(query, "seq ASC", "seq DESC", 1)
	}
	rows, e := h.store.Query(query, after, who, who, task)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var out []project.Note
	for rows.Next() {
		var n project.Note
		if e = rows.Scan(&n.Sequence, &n.Run, &n.Task, &n.Author, &n.Kind, &n.Recipient, &n.Body); e != nil {
			return nil, e
		}
		out = append(out, n)
	}
	if after < 0 {
		slices.Reverse(out)
	}
	return out, rows.Err()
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
	case "read_messages", "get_task_context":
		notes, e := h.readNotes(who, t.ID, a.After)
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
				list = append(list, fmt.Sprintf("%s on %s: %s", u.ID, u.Owner, u.Goal))
			}
		}
		return list, nil
	case "progress":
		t.Progress = project.CleanText(a.Text)
		return "ok", nil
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
		t.Checkpoint = project.CleanText(a.Text)
	case "send_message", "report_blocker", "record_decision", "publish_contract":
	default:
		return nil, errors.New("unsupported project tool")
	}
	if strings.TrimSpace(a.Text) == "" {
		return nil, errors.New("supply project text")
	}
	if a.Op != "send_message" {
		a.To = ""
	}
	if a.Request == "" {
		a.Request = project.NewID()
	}
	if a.Op == "publish_contract" {
		var prior string
		err := h.store.QueryRow("SELECT body FROM history WHERE run=? AND task=? AND kind=? ORDER BY seq DESC LIMIT 1", h.run.ID, t.ID, a.Op).Scan(&prior)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		if prior == project.CleanText(a.Text) {
			return "already published", nil
		}
	}
	res, e := h.store.Exec("INSERT OR IGNORE INTO history(run,task,author,kind,recipient,body,msgid) VALUES(?,?,?,?,?,?,?)", h.run.ID, t.ID, who, a.Op, a.To, project.CleanText(a.Text), h.run.ID+"/"+t.Token+"/"+a.Request)
	if e != nil {
		return nil, e
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return "already recorded", nil
	}
	if a.Op == "publish_contract" {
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
