// Package skills bundles the repository's Codex skill and its worker protocol.
package skills

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

//go:embed pact/SKILL.md pact/agents/openai.yaml pact/references/worker.md
var files embed.FS

//go:embed pact/references/worker.md
var Worker string

// Install stages a complete copy beside its destination. Never replace an
// existing customized skill or follow a symlink inside it.
func Install(home string) (string, error) {
	parent := filepath.Join(home, "skills")
	dst := filepath.Join(parent, "pact")
	if err := os.MkdirAll(parent, 0700); err != nil {
		return "", err
	}
	src, err := fs.Sub(files, "pact")
	if err != nil {
		return "", err
	}
	if info, e := os.Lstat(dst); e == nil {
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("unsafe skill destination %s", dst)
		}
		e = fs.WalkDir(src, ".", func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			f := filepath.Join(dst, path)
			stat, err := os.Lstat(f)
			if err != nil || stat.IsDir() != entry.IsDir() || stat.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("existing skill differs at %s", f)
			}
			if entry.IsDir() {
				return nil
			}
			expected, err := fs.ReadFile(src, path)
			if err != nil {
				return err
			}
			if !stat.Mode().IsRegular() || stat.Size() != int64(len(expected)) {
				return fmt.Errorf("existing skill differs at %s", f)
			}
			actual, err := os.ReadFile(f)
			if err != nil || !bytes.Equal(actual, expected) {
				return fmt.Errorf("existing skill differs at %s", f)
			}
			return nil
		})
		return dst, e
	} else if !errors.Is(e, fs.ErrNotExist) {
		return "", e
	}
	stage, err := os.MkdirTemp(parent, ".pact-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(stage)
	if err = os.CopyFS(stage, src); err != nil {
		return "", err
	}
	if err = os.Rename(stage, dst); err != nil {
		return "", err
	}
	return dst, nil
}
