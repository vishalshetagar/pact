package project

import (
	"time"
)

type Work struct {
	RequiredChecks [][]string
	Collaboration  bool
	RunID          string
	History        []Note
	BaseFiles      Snapshot
	Bundle         []byte
	BundleBase     string

	Task            Task
	Files           Snapshot
	Objective, Plan string
	Context         []string
}

type Result struct {
	MissingTool                 string
	Transient                   bool
	ID, Token, Summary, Problem string
	Changes                     Changes
}

type Worker struct {
	Presence

	Name string    `json:"name"`
	Seen time.Time `json:"last_seen"`
}

type Status struct {
	Name    string   `json:"workstation"`
	Workers []Worker `json:"workers"`
	Run     Run      `json:"run"`
}

type Snapshot map[string][]byte

// A nil pointer represents deletion. Empty files have a non-nil pointer.
type Changes map[string]*[]byte

func (w *Work) Original() Snapshot {
	if w.BaseFiles != nil {
		return w.BaseFiles
	}
	return w.Files
}

type Presence struct {
	Capacity string   `json:"capacity,omitempty"`
	Tools    []string `json:"tools,omitempty"`
	Paused   bool     `json:"paused,omitempty"`
	LastTip  string   `json:"last_tip,omitempty"`
}

type Message struct {
	Text  string `json:"text,omitempty"`
	To    string `json:"to,omitempty"`
	After int64  `json:"after,omitempty"`
}

type Note struct {
	Sequence                                 int64 `json:"seq"`
	Run, Task, Author, Kind, Recipient, Body string
}

type Action struct {
	Usage                            Tokens
	Topic                            string
	Automatic                        bool
	ID, Token, Op, Text, To, Request string
	After                            int64
	Patch                            Changes
}
