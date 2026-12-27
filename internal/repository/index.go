package repository

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/vishalshetagar/pact/internal/project"
)

// indexUpdates uses two Git processes per change set, regardless of file count.
// Only generated, absolute paths reach --stdin-paths. Project names go into
// the NUL-delimited index stream, so they cannot become command options.
func (r Repo) indexUpdates(ctx context.Context, temp, tip string, keys []string, changes project.Changes) ([]byte, error) {
	listing, err := r.Git(ctx, "", nil, "ls-tree", "-r", "-z", "--full-tree", tip)
	if err != nil {
		return nil, err
	}
	executable := make(map[string]bool)
	for entry := range bytes.SplitSeq(listing, []byte{0}) {
		if bytes.HasPrefix(entry, []byte("100755 ")) {
			_, name, ok := bytes.Cut(entry, []byte{'\t'})
			if ok {
				executable[string(name)] = true
			}
		}
	}

	dir, err := filepath.Abs(temp)
	if err != nil {
		return nil, err
	}
	var paths bytes.Buffer
	for i, key := range keys {
		if changes[key] == nil {
			continue
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		name := filepath.Join(dir, strconv.Itoa(i))
		if err := os.WriteFile(name, *changes[key], 0600); err != nil {
			return nil, err
		}
		fmt.Fprintln(&paths, strconv.Quote(filepath.ToSlash(name)))
	}
	var objects []string
	if paths.Len() > 0 {
		raw, err := r.Git(ctx, "", paths.Bytes(), "hash-object", "-w", "--no-filters", "--stdin-paths")
		if err != nil {
			return nil, err
		}
		objects = strings.Fields(string(raw))
	}
	var updates bytes.Buffer
	for _, key := range keys {
		if changes[key] == nil {
			fmt.Fprintf(&updates, "0 %s\t%s\x00", strings.Repeat("0", len(tip)), key)
			continue
		}
		if len(objects) == 0 || !objectID.MatchString(objects[0]) {
			return nil, errors.New("invalid response from git hash-object")
		}
		mode := "100644"
		if executable[key] {
			mode = "100755"
		}
		fmt.Fprintf(&updates, "%s %s\t%s\x00", mode, objects[0], key)
		objects = objects[1:]
	}
	if len(objects) != 0 {
		return nil, errors.New("unexpected extra Git object IDs")
	}
	return updates.Bytes(), nil
}
