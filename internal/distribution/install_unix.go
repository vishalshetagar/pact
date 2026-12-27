//go:build !windows

package distribution

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

func installPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "bin", "pact"), nil
}

func activate(staged, path string) error { return os.Rename(staged, path) }

func configurePath(dir string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	shell := filepath.Base(os.Getenv("SHELL"))
	// Login and interactive shells load different files. Only edit startup
	// files for the user's shell. Do not shadow an existing Bash login file.
	switch shell {
	case "fish":
		config := os.Getenv("XDG_CONFIG_HOME")
		if config == "" {
			config = filepath.Join(home, ".config")
		}
		return appendPath(filepath.Join(config, "fish", "conf.d", "pact.fish"), `if not contains -- "$HOME/.local/bin" $PATH
    set -gx PATH "$HOME/.local/bin" $PATH
end`)
	case "zsh":
		zdot := os.Getenv("ZDOTDIR")
		if zdot == "" {
			zdot = home
		}
		return addPOSIX(zdot, ".zshrc", ".zprofile")
	case "bash":
		login := ".profile"
		for _, file := range []string{".bash_profile", ".bash_login"} {
			if _, e := os.Stat(filepath.Join(home, file)); e == nil {
				login = file
				break
			}
		}
		return addPOSIX(home, login, ".bashrc")
	case "", "sh", "dash", "ksh":
		return addPOSIX(home, ".profile")
	default:
		if strings.Contains(":"+os.Getenv("PATH")+":", ":"+dir+":") {
			return nil
		}
		return errors.New("unsupported shell for automatic PATH setup")
	}
}

func addPOSIX(home string, names ...string) error {
	for _, name := range names {
		if err := appendPath(filepath.Join(home, name), `case ":$PATH:" in
    *":$HOME/.local/bin:"*) ;;
    *) export PATH="$HOME/.local/bin:$PATH" ;;
esac`); err != nil {
			return err
		}
	}
	return nil
}

func appendPath(path, script string) error {
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if strings.Contains(string(data), script) {
		return nil
	}
	if err = os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	out, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0644)
	if err != nil {
		return err
	}
	_, err = out.WriteString("\n# Pact CLI\n" + script + "\n")
	return errors.Join(err, out.Close())
}
