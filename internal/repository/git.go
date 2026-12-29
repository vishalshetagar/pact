// Package repository builds isolated Git snapshots and candidate integration commits.
package repository

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/vishalshetagar/pact/internal/project"
)

type Repo struct{ Dir string }

type bounded struct {
	bytes.Buffer
	limit int
}

func (b *bounded) Write(v []byte) (int, error) {
	if len(v) > b.limit-b.Len() {
		return 0, errors.New("output too large")
	}
	return b.Buffer.Write(v)
}

// Avoid io.Copy bypassing the limit through the embedded bytes.Buffer.
func (b *bounded) ReadFrom(r io.Reader) (int64, error) { return io.Copy(struct{ io.Writer }{b}, r) }

func (r Repo) Git(ctx context.Context, index string, in []byte, args ...string) ([]byte, error) {
	c := exec.CommandContext(ctx, "git", args...)
	c.Dir = r.Dir
	c.Stdin = bytes.NewReader(in)
	if index != "" {
		c.Env = append(os.Environ(), "GIT_INDEX_FILE="+index)
	}
	out := &bounded{limit: project.MaxBytes * 2}
	log := bounded{limit: 64 << 10}
	c.Stdout = out
	c.Stderr = &log
	if err := c.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("git %s: %w %s", args[0], err, strings.TrimSpace(log.String()))
	}
	return out.Bytes(), nil
}

func (r Repo) Ref(ctx context.Context, name string) (string, error) {
	b, e := r.Git(ctx, "", nil, "rev-parse", "--verify", name)
	return strings.TrimSpace(string(b)), e
}

func (r Repo) Base(ctx context.Context) (string, error) {
	b, err := r.Git(ctx, "", nil, "status", "--porcelain", "--untracked-files=normal")
	if err != nil {
		return "", err
	}
	if len(b) > 0 {
		return "", errors.New("commit or set aside pending changes first (git status)")
	}
	return r.Ref(ctx, "HEAD")
}

// ErrNoChanges marks an empty implementation, which can be retried without
// interrupting unrelated work.
var ErrNoChanges = errors.New("implementation returned no effective changes")

// Build a commit through a private index. The owner's HEAD, index and working
// files stay untouched even when a task edits a file the owner has open.
func (r Repo) Integrate(ctx context.Context, runID, tip string, t *project.Task, change project.Changes, credit ...string) (string, error) {
	if len(change) == 0 {
		if len(t.Paths) > 0 {
			return "", ErrNoChanges
		}
		return tip, nil
	}
	if len(change) > project.MaxFiles {
		return "", errors.New("too many changes")
	}
	base, err := r.Snapshot(ctx, t.Input)
	if err != nil {
		return "", err
	}
	cur := base
	if t.Input != tip {
		cur, err = r.Snapshot(ctx, tip)
		if err != nil {
			return "", err
		}
	}
	var keys []string
	for k, b := range change {
		if !project.SafePath(k) || !t.Allows(k) {
			return "", fmt.Errorf("unclaimed path %q", k)
		}
		a, had := base[k]
		v, has := cur[k]
		if had != has || !bytes.Equal(a, v) {
			return "", fmt.Errorf("conflicting edit to %q", k)
		}
		if b == nil {
			if !had {
				return "", errors.New("cannot delete missing file")
			}
			delete(cur, k)
		} else {
			cur[k] = *b
		}
		keys = append(keys, k)
	}
	if err := ValidateFiles(cur); err != nil {
		return "", err
	}
	sort.Strings(keys)
	d, err := os.MkdirTemp("", "pact-index-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(d)
	idx := filepath.Join(d, "index")
	git := func(in []byte, args ...string) (string, error) {
		b, e := r.Git(ctx, idx, in, args...)
		return strings.TrimSpace(string(b)), e
	}
	if _, err = git(nil, "read-tree", tip); err != nil {
		return "", err
	}
	updates, err := r.indexUpdates(ctx, d, tip, keys, change)
	if err != nil {
		return "", err
	}
	if _, err = git(updates, "update-index", "-z", "--index-info"); err != nil {
		return "", err
	}
	tree, e := git(nil, "write-tree")
	if e != nil {
		return "", e
	}
	parentTree, e := r.Ref(ctx, tip+"^{tree}")
	if e != nil {
		return "", e
	}
	if tree == parentTree {
		return "", ErrNoChanges
	}
	args := []string{"commit-tree", tree, "-p", tip, "-m", "pact " + runID + " / " + t.ID + " / " + t.Owner}
	if len(credit) > 0 && credit[0] != "" {
		if strings.ContainsAny(credit[0], "\r\n\x00") {
			return "", errors.New("invalid co-author")
		}
		args = append(args, "-m", "Co-authored-by: "+credit[0])
	}
	commit, e := git(nil, args...)
	if e != nil {
		return "", e
	}
	return commit, nil
}
