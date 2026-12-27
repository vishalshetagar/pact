package project

import (
	"path"
	"strings"
	"unicode"
)

func SafePath(p string) bool {
	if p == "" || p == "." || len(p) > 380 || path.Clean(p) != p || strings.HasPrefix(p, "/") || strings.ContainsAny(p, "\\:*?<>|\"") || strings.IndexFunc(p, unicode.IsControl) >= 0 {
		return false
	}
	for _, c := range strings.Split(strings.ToLower(p), "/") {
		if c == ".." || c == ".git" || c == ".codex" || c == ".env" || strings.HasPrefix(c, ".env.") || strings.HasSuffix(c, ".") || strings.HasSuffix(c, " ") || strings.HasPrefix(c, "git~") {
			return false
		}
		stem, _, _ := strings.Cut(c, ".")
		switch stem {
		case "aux", "con", "nul", "prn", "com1", "com2", "com3", "com4", "com5", "com6", "com7", "com8", "com9", "lpt1", "lpt2", "lpt3", "lpt4", "lpt5", "lpt6", "lpt7", "lpt8", "lpt9":
			return false
		}
	}
	return true
}

func covers(a, b string) bool { return a == b || strings.HasPrefix(b, a+"/") }

func overlap(a, b []string) bool {
	for _, p := range a {
		for _, q := range b {
			x, y := strings.ToLower(p), strings.ToLower(q)
			if covers(x, y) || covers(y, x) {
				return true
			}
		}
	}
	return false
}

func (s Spec) Allows(name string) bool {
	for _, p := range s.Paths {
		if covers(p, name) {
			return true
		}
	}
	return false
}
