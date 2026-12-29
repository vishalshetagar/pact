package tui

import (
	"fmt"
	"sort"
	"strings"

	"github.com/vishalshetagar/pact/internal/project"
)

func details(t project.Task) []string {
	var lines []string
	if t.State == "done" {
		return lines
	}
	if t.Progress != "" {
		lines = append(lines, t.Progress)
	}
	if t.Waiting != "" {
		lines = append(lines, "Waiting for "+t.Waiting)
	}
	if t.Retry != "" {
		lines = append(lines, "Previous attempt · "+t.Retry)
	}
	if len(t.ChangedFiles) > 0 {
		lines = append(lines, "Checkpoint · "+strings.Join(t.ChangedFiles, ", "))
	}
	return lines
}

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
		for _, line := range details(t) {
			fmt.Println("    " + project.CleanText(line))
		}
	}
	if len(r.Usage) > 0 {
		fmt.Printf("Observed tokens · %d total\n", r.Report().Observed.Total)
	}
	if r.Detail != "" {
		fmt.Println(project.CleanText(r.Detail))
	}
}
