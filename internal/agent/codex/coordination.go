package codex

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/vishalshetagar/pact/internal/project"
)

type MissingTool struct{ Name string }

func (e *MissingTool) Error() string { return e.Name + " unavailable on this device" }

func (rt *runtimeTask) check(text string) (any, error) {
	for _, cmd := range rt.work.RequiredChecks {
		if len(cmd) == 0 || strings.Join(cmd, " ") != text || !slices.ContainsFunc(rt.device.ApprovedChecks(), func(local []string) bool { return slices.Equal(local, cmd) }) {
			continue
		}
		if _, err := ResolveTool(cmd[0]); err != nil {
			rt.missing = cmd[0]
			if len(rt.work.Task.Paths) == 0 {
				return nil, &MissingTool{Name: cmd[0]}
			}
			return fields{"status": "deferred", "passed": false, "reason": cmd[0] + " unavailable locally. Required host check will run after integration."}, nil
		}
	}
	return rt.device.RunCheck(rt.ctx, rt.dir, text)
}

// Piggyback updates on the current Codex turn. A quiet project never requires
// another model request just to poll the inbox.
func (rt *runtimeTask) inbox(op string, after int64) ([]project.Note, error) {
	rt.lastRead = time.Now()
	v, err := rt.device.Send(rt.work, project.Action{Op: op, After: after})
	if err != nil {
		return nil, err
	}
	notes, ok := v.([]project.Note)
	if !ok {
		b, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		if err = json.Unmarshal(b, &notes); err != nil {
			return nil, err
		}
	}
	for _, n := range notes {
		rt.cursor = max(rt.cursor, n.Sequence)
	}
	return notes, nil
}

func handoffPreviews(handoffs []string) string {
	var parts []string
	for _, s := range handoffs {
		limit := max(100, min(1000, 4000/len(handoffs)))
		if chars := []rune(s); len(chars) > limit {
			s = string(chars[:limit]) + "…"
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, "\n")
}

func planPage(doc string, offset int64) (fields, error) {
	if offset < 0 || offset > int64(len(doc)) || offset < int64(len(doc)) && !utf8.RuneStart(doc[offset]) {
		return nil, errors.New("invalid plan byte offset")
	}
	end := min(len(doc), int(offset)+8000)
	for end < len(doc) && !utf8.RuneStart(doc[end]) {
		end--
	}
	return fields{"text": doc[offset:end], "next": end, "bytes": len(doc)}, nil
}

// Keep the introduction and prioritize paragraphs that mention the current
// assignment. The complete immutable document stays accessible through read_plan.
func planExcerpt(doc string, s project.Spec) string {
	const budget = 4400
	if len(doc) <= budget {
		return doc
	}
	if json.Valid([]byte(doc)) {
		return "Structured plan. This task's full spec is in Assignment."
	}
	words := func(v string) []string {
		return strings.FieldsFunc(strings.ToLower(v), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	}
	terms := map[string]bool{}
	for _, w := range words(s.ID + " " + s.Goal + " " + strings.Join(s.Paths, " ")) {
		if len(w) > 3 {
			terms[w] = true
		}
	}
	type part struct {
		pos, score int
		text       string
	}
	var parts []part
	for i, para := range strings.Split(strings.ReplaceAll(doc, "\r\n", "\n"), "\n\n") {
		score := 0
		seen := map[string]bool{}
		for _, w := range words(para) {
			if terms[w] && !seen[w] {
				score++
				seen[w] = true
			}
		}
		if i == 0 {
			score += 1000
		}
		if score > 0 {
			parts = append(parts, part{i, score, para})
		}
	}
	slices.SortStableFunc(parts, func(a, b part) int { return b.score - a.score })
	left := budget
	var selected []part
	for _, p := range parts {
		if left < 100 {
			break
		}
		n := min(len(p.text), left-2)
		if p.pos == 0 && len(parts) > 1 {
			n = min(n, 700)
		}
		for n < len(p.text) && !utf8.RuneStart(p.text[n]) {
			n--
		}
		p.text = p.text[:n]
		selected = append(selected, p)
		left -= n + 2
	}
	slices.SortFunc(selected, func(a, b part) int { return a.pos - b.pos })
	var out strings.Builder
	for _, p := range selected {
		out.WriteString(p.text)
		out.WriteString("\n\n")
	}
	return out.String()
}
