package app

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"

	"github.com/vishalshetagar/pact/internal/project"
)

func (h *Host) document(s project.Snapshot) (string, error) {
	plans := h.plans
	if len(plans) == 0 {
		plans = []string{h.cfg.Plan}
	}
	var doc strings.Builder
	for _, k := range plans {
		b, ok := s[k]
		if v, local := h.local[k]; local {
			b = []byte(v)
			ok = true
		}
		if !ok || len(strings.TrimSpace(string(b))) == 0 {
			return "", fmt.Errorf("missing plan %q", k)
		}
		if len(plans) > 1 {
			if strings.HasSuffix(k, ".json") {
				return "", errors.New("use a single JSON plan or multiple Markdown documents")
			}
			fmt.Fprintf(&doc, "\n## %s\n", k)
		}
		doc.Write(b)
	}
	if doc.Len() > 128<<10 {
		return "", errors.New("plan exceeds 128 KiB")
	}
	return doc.String(), nil
}

func digest(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
