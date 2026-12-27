package repository

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"

	"github.com/vishalshetagar/pact/internal/project"
)

var objectID = regexp.MustCompile("^(?:[a-f0-9]{40}|[a-f0-9]{64})$")

func (r Repo) Bundle(ctx context.Context, commit, previous string) ([]byte, string, error) {
	if !objectID.MatchString(commit) {
		return nil, "", errors.New("invalid commit")
	}
	if previous == commit {
		return nil, previous, nil
	}
	ref := "refs/pact/transfer/" + project.NewID()
	if _, e := r.Git(ctx, "", nil, "update-ref", ref, commit); e != nil {
		return nil, "", e
	}
	defer r.Git(context.Background(), "", nil, "update-ref", "-d", ref, commit)
	args := []string{"bundle", "create", "-", ref}
	base := ""
	if objectID.MatchString(previous) {
		if _, e := r.Git(ctx, "", nil, "merge-base", "--is-ancestor", previous, commit); e == nil {
			args = append(args, "^"+previous)
			base = previous
		}
	}
	b, e := r.Git(ctx, "", nil, args...)
	if len(b) > project.MaxBytes {
		return nil, "", errors.New("Git bundle exceeds 12 MiB, run with archive-only transfer")
	}
	return b, base, e
}

func (r Repo) ImportBundle(ctx context.Context, w project.Work) error {
	if len(w.Bundle) == 0 && w.BundleBase == "" {
		return nil
	}
	if !objectID.MatchString(w.Task.Input) {
		return errors.New("invalid assignment tip")
	}
	if e := os.MkdirAll(r.Dir, 0700); e != nil {
		return e
	}
	if _, e := r.Git(ctx, "", nil, "init", "--bare", "-q"); e != nil {
		return e
	}
	if len(w.Bundle) > 0 {
		p := filepath.Join(r.Dir, "incoming.bundle")
		if e := os.WriteFile(p, w.Bundle, 0600); e != nil {
			return e
		}
		defer os.Remove(p)
		if _, e := r.Git(ctx, "", nil, "bundle", "verify", p); e != nil {
			return e
		}
		if _, e := r.Git(ctx, "", nil, "-c", "transfer.fsckObjects=true", "bundle", "unbundle", p); e != nil {
			return e
		}
	}
	if _, e := r.Git(ctx, "", nil, "cat-file", "-e", w.Task.Input+"^{commit}"); e != nil {
		return e
	}
	_, e := r.Git(ctx, "", nil, "update-ref", "refs/heads/pact-snapshot", w.Task.Input)
	return e
}
