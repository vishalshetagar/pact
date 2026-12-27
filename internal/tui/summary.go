package tui

import (
	"fmt"
	"sort"

	"github.com/vishalshetagar/pact/internal/project"
)

func Show(st project.Status) {
	r := st.Run
	fmt.Printf("pact  /  %s   ·   %d workers\n", project.CleanText(st.Name), len(st.Workers))
	sort.Slice(st.Workers, func(i, j int) bool { return st.Workers[i].Name < st.Workers[j].Name })
	for _, w := range st.Workers {
		fmt.Printf("  %s", w.Name)
	}
	fmt.Println()
	if r.ID == "" {
		fmt.Println("Waiting for an objective.")
		return
	}
	fmt.Printf("Run %s   %s   %s\n", r.ID, r.State, r.Branch)
	for _, t := range r.Tasks {
		fmt.Printf("  %-12s %-16s %-14s %s\n", t.State, t.Owner, t.ID, project.CleanText(t.Goal))
	}
	if r.Detail != "" {
		fmt.Println(project.CleanText(r.Detail))
	}
}
