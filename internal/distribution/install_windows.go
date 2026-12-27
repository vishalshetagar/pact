package distribution

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func installPath() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "Programs", "Pact", "pact.exe"), nil
}

func configurePath(dir string) error {
	key, _, err := registry.CreateKey(registry.CURRENT_USER, "Environment", registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	if err = extendPath(key, dir); err != nil {
		return err
	}
	// Notify Explorer so new terminals inherit the new user PATH.
	msg, _ := windows.UTF16PtrFromString("Environment")
	windows.NewLazySystemDLL("user32.dll").NewProc("SendMessageTimeoutW").Call(
		0xffff, 0x001a, 0, uintptr(unsafe.Pointer(msg)), 0x0002, 2000, 0)
	return nil
}

func extendPath(key registry.Key, dir string) error {
	path, kind, err := key.GetStringValue("Path")
	if err != nil && !errors.Is(err, registry.ErrNotExist) {
		return err
	}
	for _, part := range strings.Split(path, ";") {
		if strings.EqualFold(filepath.Clean(strings.Trim(part, "\" ")), filepath.Clean(dir)) {
			return nil
		}
	}
	if path != "" {
		dir += ";" + path
	}
	if kind == registry.EXPAND_SZ {
		return key.SetExpandStringValue("Path", dir)
	}
	return key.SetStringValue("Path", dir)
}

// Windows keeps running images open. Rename the previous image first and
// retain it for recovery if installing the new image fails.
func activate(staged, path string) error {
	if _, err := os.Lstat(path); os.IsNotExist(err) {
		return os.Rename(staged, path)
	}
	backup := path + ".previous"
	if _, err := os.Lstat(backup); err == nil {
		if err := validateBinary(backup); err != nil {
			return err
		}
		if err = os.Remove(backup); err != nil {
			return fmt.Errorf("close older Pact processes and retry: %w", err)
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := os.Rename(path, backup); err != nil {
		return err
	}
	if err := os.Rename(staged, path); err != nil {
		return errors.Join(err, os.Rename(backup, path))
	}
	// If still running, the previous image is reclaimed on the next update.
	_ = os.Remove(backup)
	return nil
}
