package project

// Activity omits logs, evidence output and completed handoffs. Full records
// remain available through status and sequence-based inbox queries.
type Activity struct {
	Name      string       `json:"workstation"`
	Run       string       `json:"run"`
	State     string       `json:"state"`
	Tip       string       `json:"tip"`
	Detail    string       `json:"detail,omitempty"`
	Workers   []Worker     `json:"workers"`
	Done      int          `json:"done"`
	Tasks     []Assignment `json:"unfinished"`
	Contracts []Note       `json:"contracts,omitempty"`
}

type Assignment struct {
	ID       string   `json:"id"`
	State    string   `json:"state"`
	Goal     string   `json:"goal"`
	Owner    string   `json:"worker,omitempty"`
	Target   string   `json:"target,omitempty"`
	Paths    []string `json:"paths,omitempty"`
	Files    []string `json:"changed_files,omitempty"`
	Progress string   `json:"progress,omitempty"`
	Waiting  string   `json:"waiting,omitempty"`
	Retry    string   `json:"retry,omitempty"`
}

func preview(text string) string {
	if chars := []rune(text); len(chars) > 240 {
		return string(chars[:240]) + "…"
	}
	return text
}

func (s Status) Activity(contracts []Note) Activity {
	r := s.Run
	out := Activity{Name: s.Name, Run: r.ID, State: r.State, Tip: r.Tip, Detail: preview(r.Detail), Workers: s.Workers, Tasks: []Assignment{}}
	for _, t := range r.Tasks {
		if t.State == "done" {
			out.Done++
			continue
		}
		out.Tasks = append(out.Tasks, Assignment{ID: t.ID, State: t.State, Goal: preview(t.Goal), Owner: t.Owner, Target: t.Target, Paths: t.Paths, Files: t.ChangedFiles, Progress: preview(t.Progress), Waiting: t.Waiting, Retry: preview(t.Retry)})
	}
	for _, n := range contracts {
		n.Body = preview(n.Body)
		out.Contracts = append(out.Contracts, n)
	}
	return out
}
