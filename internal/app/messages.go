package app

import (
	"errors"
	"strings"

	"github.com/vishalshetagar/pact/internal/project"
)

// Explicit task addresses cannot collide with a device ID or the lead.
func (h *Host) recipient(id string) (string, bool) {
	if id == "" || id == "host" {
		return id, true
	}
	if _, ok := h.workers[id]; ok {
		return id, true
	}
	task := strings.TrimPrefix(id, "task:")
	if h.run.Task(task) != nil {
		return "task:" + task, true
	}
	return "", false
}

// The caller supplies the authenticated device identity, never the message.
func (h *Host) channel(who, op string, m project.Message) (any, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if m.After < 0 {
		return nil, errors.New("invalid cursor")
	}
	if op == "history" && who == "host" {
		return h.notes(who, "", m.After, true)
	}
	if h.run.ID == "" {
		return nil, errors.New("no current run")
	}
	task := ""
	for _, t := range h.run.Tasks {
		if t.State == "running" && t.Owner == who {
			task = t.ID
			break
		}
	}
	if op == "inbox" {
		return h.readNotes(who, task, m.After)
	}
	to, ok := h.recipient(m.To)
	if op != "message" || len(m.Text) > 4096 || strings.TrimSpace(project.CleanText(m.Text)) == "" || !ok {
		return nil, errors.New("supply up to 4096 bytes and a known task or device")
	}
	res, e := h.store.Exec("INSERT INTO history(run,task,author,kind,recipient,body,msgid) VALUES(?,?,?,?,?,?,?)", h.run.ID, task, who, "send_message", to, project.CleanText(m.Text), project.NewID())
	if e != nil {
		return nil, e
	}
	seq, e := res.LastInsertId()
	if e != nil {
		return nil, e
	}
	h.run.Log("message #%d by %s", seq, who)
	return seq, h.save()
}
