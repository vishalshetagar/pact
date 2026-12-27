package repository

import (
	"bytes"
	"context"
	"errors"
	"sync"

	"github.com/vishalshetagar/pact/internal/project"
)

// SnapshotCache retains one immutable Git archive. Concurrent assignments for
// the same commit share the Git process, but each gets independent file data.
type SnapshotCache struct {
	mu          sync.Mutex
	dir, commit string
	files       project.Snapshot
}

func (c *SnapshotCache) Load(ctx context.Context, repo Repo, commit string) (project.Snapshot, error) {
	if !objectID.MatchString(commit) {
		return nil, errors.New("snapshot cache requires a full commit ID")
	}
	files, err := c.load(ctx, repo, commit)
	if err != nil {
		return nil, err
	}
	out := make(project.Snapshot, len(files))
	for name, data := range files {
		out[name] = bytes.Clone(data)
	}
	return out, nil
}

func (c *SnapshotCache) load(ctx context.Context, repo Repo, commit string) (project.Snapshot, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if c.dir == repo.Dir && c.commit == commit {
		return c.files, nil
	}
	files, err := repo.Snapshot(ctx, commit)
	if err != nil {
		return nil, err
	}
	c.dir, c.commit, c.files = repo.Dir, commit, files
	return files, nil
}
