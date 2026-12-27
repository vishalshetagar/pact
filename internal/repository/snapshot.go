package repository

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/vishalshetagar/pact/internal/project"
)

func ValidateFiles(s project.Snapshot) error {
	total := 0
	seen := map[string]bool{}
	if len(s) > project.MaxFiles {
		return errors.New("project exceeds 3000 files")
	}
	for k, b := range s {
		total += len(b)
		if total > project.MaxBytes {
			return errors.New("project exceeds 12 MiB")
		}
		if !project.SafePath(k) || !filepath.IsLocal(k) || seen[strings.ToLower(k)] {
			return fmt.Errorf("unsafe or duplicate filename %q", k)
		}
		seen[strings.ToLower(k)] = true
	}
	for k := range seen {
		for p := path.Dir(k); p != "."; p = path.Dir(p) {
			if seen[p] {
				return fmt.Errorf("file masks directory %s", p)
			}
		}
	}
	return nil
}

func (r Repo) Snapshot(ctx context.Context, ref string) (project.Snapshot, error) {
	raw, err := r.Git(ctx, "", nil, "archive", "--format=tar", ref)
	if err != nil {
		return nil, err
	}
	tr := tar.NewReader(bytes.NewReader(raw))
	s := project.Snapshot{}
	for {
		h, e := tr.Next()
		if e == io.EOF {
			break
		}
		if e != nil {
			return nil, e
		}
		if h.Typeflag == tar.TypeDir || h.Typeflag == tar.TypeXGlobalHeader {
			continue
		}
		if h.Typeflag != tar.TypeReg {
			return nil, fmt.Errorf("unsupported archive entry %q (regular files only)", h.Name)
		}
		if !project.SafePath(h.Name) {
			return nil, fmt.Errorf("refusing to distribute %q", h.Name)
		}
		s[h.Name], e = io.ReadAll(tr)
		if e != nil {
			return nil, e
		}
	}
	return s, ValidateFiles(s)
}

func Checkout(s project.Snapshot) (string, error) {
	if err := ValidateFiles(s); err != nil {
		return "", err
	}
	d, e := os.MkdirTemp("", "pact-task-")
	if e != nil {
		return "", e
	}
	for k, b := range s {
		p := filepath.Join(d, filepath.FromSlash(k))
		if e = os.MkdirAll(filepath.Dir(p), 0700); e == nil {
			e = os.WriteFile(p, b, 0600)
		}
		if e != nil {
			os.RemoveAll(d)
			return "", e
		}
	}
	return d, nil
}

func ReadChanges(d string, s project.Snapshot, spec project.Spec) (project.Changes, error) {
	out := project.Changes{}
	for k := range s {
		out[k] = nil
	}
	root, err := os.OpenRoot(d)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	total := 0
	err = filepath.WalkDir(d, func(p string, ent os.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if ent.IsDir() {
			return nil
		}
		name, e := filepath.Rel(d, p)
		if e != nil {
			return e
		}
		k := filepath.ToSlash(name)
		if !ent.Type().IsRegular() || !project.SafePath(k) {
			return fmt.Errorf("unsupported file %q", k)
		}
		f, e := root.Open(name)
		if e != nil {
			return e
		}
		defer f.Close()
		b, e := io.ReadAll(io.LimitReader(f, project.MaxBytes+1))
		if e != nil {
			return e
		}
		total += len(b)
		if total > project.MaxBytes {
			return errors.New("worker output exceeds project size limit")
		}
		if orig, ok := s[k]; ok && bytes.Equal(orig, b) {
			delete(out, k)
			return nil
		}
		if !spec.Allows(k) {
			return fmt.Errorf("worker changed unclaimed file %q", k)
		}
		out[k] = &b
		return nil
	})
	if err != nil {
		return nil, err
	}
	for k := range out {
		if !spec.Allows(k) {
			return nil, fmt.Errorf("worker deleted unclaimed file %q", k)
		}
	}
	return out, nil
}
