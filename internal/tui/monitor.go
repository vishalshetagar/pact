// Package tui renders interactive and plain-text workstation status.
package tui

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/vishalshetagar/pact/internal/project"
)

var accent = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("80"))
var muted = lipgloss.NewStyle().Foreground(lipgloss.Color("245"))

type snapshotMsg struct {
	status project.Status
	err    error
}

type refresh struct{}

type monitor struct {
	fetch                 func(*project.Status) error
	state                 project.Status
	tab                   string
	width, height, offset int
	err                   error
}

func (m monitor) poll() tea.Msg {
	var st project.Status
	e := m.fetch(&st)
	return snapshotMsg{st, e}
}

func (m monitor) Init() tea.Cmd { return m.poll }

func (m monitor) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch x := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = x.Width
		m.height = x.Height
	case tea.KeyMsg:
		switch x.String() {
		case "ctrl+c", "q", "esc":
			return m, tea.Quit
		case "a", "t", "l", "s":
			m.tab = x.String()
			m.offset = 0
		case "up", "k":
			m.offset = max(m.offset-1, 0)
		case "down", "j":
			m.offset++
		}
	case snapshotMsg:
		m.state = x.status
		m.err = x.err
		return m, tea.Tick(time.Second, func(time.Time) tea.Msg { return refresh{} })
	case refresh:
		return m, m.poll
	}
	return m, nil
}

func (m monitor) View() string {
	if m.err != nil {
		return "Host unavailable · " + project.CleanText(m.err.Error()) + "\nq quit\n"
	}
	s := m.state
	r := s.Run
	count := 0
	for _, t := range r.Tasks {
		if t.State == "done" {
			count++
		}
	}
	title := fmt.Sprintf("pact   /   %s      %s   %s", project.CleanText(s.Name), r.ID, r.State)
	if s.Name == "" {
		title = "pact   /   connecting…"
	}
	var rows []string
	usage := r.Report()
	if len(r.Usage) > 0 {
		rows = append(rows, fmt.Sprintf("OBSERVED TOKENS   %d total   %d uncached input   %d cached   %d output", usage.Observed.Total, usage.Observed.Uncached, usage.Observed.Cached, usage.Observed.Output))
	}
	if m.tab == "a" || m.tab == "s" {
		rows = append(rows, "AGENTS")
		sort.Slice(s.Workers, func(i, j int) bool { return s.Workers[i].Name < s.Workers[j].Name })
		for _, w := range s.Workers {
			state := "ready"
			if w.Paused {
				state = "paused"
			} else if w.Capacity == "exhausted" {
				state = "unavailable"
			} else {
				for _, t := range r.Tasks {
					if t.Owner == w.Name && t.State == "running" {
						state = t.ID
					}
				}
			}
			if v, ok := usage.ByDevice[w.Name]; ok {
				state += fmt.Sprintf("   %d tokens", v.Total)
			}
			rows = append(rows, fmt.Sprintf("  %-25s   %-13s %s", w.Name, w.Capacity, state))
			if m.tab == "a" {
				rows = append(rows, "    tools  "+strings.Join(w.Tools, ", "))
			}
		}
	}
	if m.tab == "t" || m.tab == "s" {
		rows = append(rows, "TASKS")
		for _, t := range r.Tasks {
			rows = append(rows, fmt.Sprintf("  %-10s  %-14s %-15s %s", t.State, t.ID, t.Owner, t.Goal))
			for _, line := range details(t) {
				rows = append(rows, "    "+line)
			}
		}
	}
	if m.tab == "l" || m.tab == "s" {
		rows = append(rows, "ACTIVITY")
		for i := len(r.Events) - 1; i >= 0; i-- {
			rows = append(rows, "  "+r.Events[i])
		}
	}
	var out strings.Builder
	fmt.Fprintln(&out, accent.Render(title))
	fmt.Fprintf(&out, "%d connected   ·   %d/%d integrated   ·   %s\n", len(s.Workers), count, len(r.Tasks), r.Branch)
	if r.Detail != "" {
		fmt.Fprintln(&out, project.CleanText(r.Detail))
	}
	n := max(1, m.height-6)
	offset := min(m.offset, max(0, len(rows)-n))
	for _, line := range rows[offset:min(offset+n, len(rows))] {
		line = project.CleanText(line)
		if !strings.HasPrefix(line, " ") {
			line = accent.Render(line)
		}
		fmt.Fprintln(&out, lipgloss.NewStyle().MaxWidth(max(20, m.width-1)).MaxHeight(1).Render(line))
	}
	fmt.Fprint(&out, muted.Render("[s] Summary   [a] Agents   [t] Tasks   [l] Logs   ↑↓ Scroll   [q] Quit"))
	return out.String()
}

func Run(ctx context.Context, fetch func(*project.Status) error) error {
	_, e := tea.NewProgram(monitor{fetch: fetch, tab: "s", width: 96, height: 25}, tea.WithAltScreen(), tea.WithContext(ctx)).Run()
	return e
}
