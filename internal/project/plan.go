package project

import (
	"errors"
	"fmt"
	"strings"
)

type Plan struct {
	Tasks []Spec `json:"tasks"`
}

type Spec struct {
	Tools  []string `json:"tools,omitempty"`
	Checks []string `json:"checks,omitempty"`

	ID    string   `json:"id"`
	Goal  string   `json:"goal"`
	Paths []string `json:"paths"`
	Needs []string `json:"needs"`
}

func (p Plan) Validate() error {
	if len(p.Tasks) < 1 || len(p.Tasks) > 64 {
		return errors.New("plan must contain 1–64 tasks")
	}
	all := map[string]Spec{}
	for _, s := range p.Tasks {
		if len(s.ID) > 40 || !SafePath(s.ID) || strings.ContainsAny(s.ID, " /") || strings.TrimSpace(s.Goal) == "" || len(s.Goal) > 8192 || len(s.Paths) > 64 {
			return fmt.Errorf("invalid task %q", s.ID)
		}
		if _, exists := all[s.ID]; exists {
			return fmt.Errorf("duplicate task %q", s.ID)
		}
		if len(s.Needs) > 64 || len(s.Tools) > 16 || len(s.Checks) > 32 {
			return fmt.Errorf("too many task constraints on %s", s.ID)
		}
		for _, check := range s.Checks {
			if strings.TrimSpace(check) == "" || len(check) > 1024 {
				return fmt.Errorf("invalid acceptance check in %s", s.ID)
			}
		}
		for _, k := range s.Tools {
			if !SafePath(k) || strings.ContainsAny(k, "/ ") {
				return fmt.Errorf("invalid tool %q", k)
			}
		}
		for _, p := range s.Paths {
			if !SafePath(p) {
				return fmt.Errorf("invalid write path %q in %s (use a file or directory without trailing slash)", p, s.ID)
			}
		}
		all[s.ID] = s
	}
	state := map[string]int{}
	var visit func(string) error
	visit = func(k string) error {
		s, ok := all[k]
		if !ok {
			return fmt.Errorf("missing dependency %q", k)
		}
		if state[k] == 1 {
			return fmt.Errorf("dependency cycle at %s", k)
		}
		if state[k] == 2 {
			return nil
		}
		state[k] = 1
		for _, n := range s.Needs {
			if err := visit(n); err != nil {
				return err
			}
		}
		state[k] = 2
		return nil
	}
	for _, s := range p.Tasks {
		if err := visit(s.ID); err != nil {
			return err
		}
	}
	return nil
}
