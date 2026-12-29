package app

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
	"github.com/vishalshetagar/pact/skills"
)

func installSkillCLI(_ *cobra.Command, _ []string) error {
	home := os.Getenv("CODEX_HOME")
	if home == "" {
		dir, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		home = filepath.Join(dir, ".codex")
	}
	path, err := skills.Install(home)
	if err != nil {
		return err
	}
	fmt.Printf("Pact skill ready at %s. Start a fresh Codex session and use $pact.\n", path)
	return nil
}
