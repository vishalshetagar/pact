// Package distribution installs Pact for the current user and applies verified releases.
package distribution

import (
	"debug/buildinfo"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/gofrs/flock"
)

const maxBinary = 128 << 20

func AssetName(goos, arch string) string {
	switch goos + "/" + arch {
	case "windows/amd64":
		return "pact-setup-windows-amd64.exe"
	case "darwin/arm64", "darwin/amd64", "linux/amd64", "linux/arm64":
		return "pact-" + goos + "-" + arch + ".tar.gz"
	}
	return ""
}

// Installer executables only install on a no-argument launch.
func IsSetup() bool {
	exe, err := os.Executable()
	return err == nil && strings.HasPrefix(strings.ToLower(filepath.Base(exe)), "pact-setup-")
}

func Install() (string, error) {
	path, err := installPath()
	if err != nil {
		return "", err
	}
	source, err := os.Executable()
	if err != nil {
		return "", err
	}
	in, err := os.Open(source)
	if err != nil {
		return "", err
	}
	defer in.Close()
	if current, e := os.Stat(path); e == nil {
		info, err := in.Stat()
		if err != nil {
			return "", err
		}
		if os.SameFile(info, current) {
			return path, configurePath(filepath.Dir(path))
		}
	}
	if err = replace(path, in); err != nil {
		return "", err
	}
	if err = configurePath(filepath.Dir(path)); err != nil {
		return path, fmt.Errorf("installed %s but could not configure PATH: %w", path, err)
	}
	return path, nil
}

func validateBinary(path string) error {
	info, err := buildinfo.ReadFile(path)
	if err != nil || info.Path != "github.com/vishalshetagar/pact/cmd/pact" {
		return fmt.Errorf("%s is not a Pact executable", path)
	}
	var goos, arch string
	for _, s := range info.Settings {
		switch s.Key {
		case "GOOS":
			goos = s.Value
		case "GOARCH":
			arch = s.Value
		}
	}
	if goos != runtime.GOOS || arch != runtime.GOARCH {
		return errors.New("wrong Pact platform")
	}
	return nil
}

// Stage on the destination filesystem. Never truncate the working executable.
func replace(path string, src io.Reader) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	lock := flock.New(filepath.Join(dir, ".pact-install.lock"))
	ok, err := lock.TryLock()
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("another Pact install or update is running")
	}
	defer lock.Unlock()
	if st, err := os.Lstat(path); err == nil {
		if !st.Mode().IsRegular() {
			return fmt.Errorf("refusing to replace non-regular file %s", path)
		}
		if err := validateBinary(path); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	f, err := os.CreateTemp(dir, ".pact-new-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	n, err := io.Copy(f, io.LimitReader(src, maxBinary+1))
	if err != nil {
		return err
	}
	if n == 0 || n > maxBinary {
		return errors.New("invalid executable size")
	}
	if err = f.Chmod(0755); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if err = validateBinary(f.Name()); err != nil {
		return err
	}
	return activate(f.Name(), path)
}
