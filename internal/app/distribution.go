package app

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/vishalshetagar/pact/internal/distribution"
)

func installCLI(c *cobra.Command, _ []string) error {
	path, err := distribution.Install()
	if err != nil {
		return err
	}
	fmt.Fprintf(c.OutOrStdout(), "Installed Pact at %s. Open a new terminal and run pact --help.\n", path)
	return nil
}

func updateCLI(c *cobra.Command, _ []string) error {
	check, err := c.Flags().GetBool("check")
	if err != nil {
		return err
	}
	msg, err := distribution.Update(c.Context(), check)
	if err != nil {
		return err
	}
	fmt.Fprintln(c.OutOrStdout(), msg)
	return nil
}

func verifyCLI(c *cobra.Command, args []string) error {
	tag, err := distribution.VerifyFile(args[0])
	if err != nil {
		return err
	}
	fmt.Fprintf(c.OutOrStdout(), "Verified Pact %s signature and SHA-256 for %q.\n", tag, args[0])
	return nil
}
