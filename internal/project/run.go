// Package project defines plans, task leases, scheduling rules and shared work data.
package project

import (
	"fmt"
	"time"
)

type Task struct {
	Target       string    `json:"target,omitempty"`
	RetryBase    int       `json:"retry_base,omitempty"`
	Waiting      string    `json:"waiting,omitempty"`
	ChangedFiles []string  `json:"changed_files,omitempty"`
	Started      time.Time `json:"started,omitzero"`
	Progress     string    `json:"progress,omitempty"`
	Checkpoint   string    `json:"checkpoint,omitempty"`
	Revision     int64     `json:"revision,omitempty"`
	Retry        string    `json:"retry,omitempty"`

	Spec
	State   string    `json:"state"`
	Owner   string    `json:"worker,omitempty"`
	Attempt int       `json:"attempt"`
	Token   string    `json:"lease,omitempty"`
	Until   time.Time `json:"expires"`
	Input   string    `json:"input,omitempty"`
	Summary string    `json:"summary,omitempty"`
	Commit  string    `json:"commit,omitempty"`
}

type Run struct {
	Timing         Timing     `json:"timing"`
	RequiredChecks [][]string `json:"required_checks,omitempty"`
	Usage          []Sample   `json:"usage,omitempty"`
	PlanDigest     string     `json:"plan_digest,omitempty"`
	Evidence       []Evidence `json:"evidence,omitempty"`
	Repairs        int        `json:"repairs"`
	Request        string     `json:"request,omitempty"`
	ID             string     `json:"id"`
	Objective      string     `json:"objective"`
	State          string     `json:"state"`
	Base           string     `json:"base"`
	Tip            string     `json:"tip"`
	Branch         string     `json:"branch"`
	Tasks          []Task     `json:"tasks"`
	Detail         string     `json:"detail,omitempty"`
	Events         []string   `json:"events"`
}

func (r *Run) Log(format string, args ...any) {
	r.Events = append(r.Events, time.Now().UTC().Format(time.RFC3339)+" "+fmt.Sprintf(format, args...))
}

func (r *Run) Active() bool {
	return r.State == "planning" || r.State == "running" || r.State == "checking"
}

func (r *Run) Task(key string) *Task {
	for i := range r.Tasks {
		if r.Tasks[i].ID == key {
			return &r.Tasks[i]
		}
	}
	return nil
}

type Evidence struct {
	Commit  string   `json:"commit"`
	Command []string `json:"command"`
	Exit    int      `json:"exit"`
	Output  string   `json:"output"`
}
