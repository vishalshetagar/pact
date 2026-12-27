package repository_test

import (
	"context"
	"errors"
	"testing"

	"github.com/vishalshetagar/pact/internal/demo"
	"github.com/vishalshetagar/pact/internal/repository"
)

func TestSnapshotCacheIsolation(t *testing.T) {
	ctx := t.Context()
	repo, err := demo.Create(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	tip, err := repo.Base(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var cache repository.SnapshotCache
	first, err := cache.Load(ctx, repo, tip)
	if err != nil {
		t.Fatal(err)
	}
	original := string(first["plan.json"])
	first["plan.json"][0] = '!'
	delete(first, "go.mod")
	next, err := cache.Load(ctx, repo, tip)
	if err != nil {
		t.Fatal(err)
	}
	if string(next["plan.json"]) != original || next["go.mod"] == nil {
		t.Fatal("worker modified cached files")
	}
	if _, err = cache.Load(ctx, repo, "HEAD"); err == nil {
		t.Fatal("mutable ref cached")
	}
	cancelled, stop := context.WithCancel(ctx)
	stop()
	if _, err = cache.Load(cancelled, repo, tip); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled request returned %v", err)
	}
}
