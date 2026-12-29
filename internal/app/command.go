// Package app wires the CLI to the lead workstation, local controls and worker sessions.
package app

import (
	"time"

	"github.com/spf13/cobra"

	"github.com/vishalshetagar/pact/internal/buildinfo"
)

func Command() *cobra.Command {
	root := &cobra.Command{Use: "pact", Version: buildinfo.Version, Short: "Parallel Agent Coordination Tool", SilenceUsage: true, SilenceErrors: true}
	root.CompletionOptions.DisableDefaultCmd = true
	root.PersistentFlags().String("workstation", "", "select a local workstation by name")
	add := func(use, help string, n int, fn func(*cobra.Command, []string) error) *cobra.Command {
		c := &cobra.Command{Use: use, Short: help, Args: cobra.ExactArgs(n), RunE: fn}
		root.AddCommand(c)
		return c
	}
	add("install-skill", "Install the bundled Pact workflow in this user's Codex skills", 0, installSkillCLI)
	add("install", "Install Pact for this user and configure PATH", 0, installCLI)
	add("verify FILE", "Verify an installer with the adjacent SHA256SUMS and SHA256SUMS.sig", 1, verifyCLI)
	add("update", "Install the latest stable Pact release from GitHub", 0, updateCLI).Flags().Bool("check", false, "Check for an update without installing it")
	add("doctor", "Check local Git, Codex and LAN prerequisites", 0, func(c *cobra.Command, _ []string) error { return doctor(c.Context()) })
	add("demo", "Run an offline two-worker example with a real Git branch and Go test", 0, func(c *cobra.Command, _ []string) error { return runDemo(c.Context()) })
	for _, verb := range []string{"create", "host"} {
		desc := "Reopen this repository's workstation"
		if verb == "create" {
			desc = "Create and serve a workstation in this repository"
		}
		c := add(verb+" NAME", desc, 1, serveCLI)
		if verb == "create" {
			c.Flags().StringArray("plan", nil, "tracked plan path, repeat for multiple Markdown files")
			c.Flags().StringArray("local-plan", nil, "preview and explicitly share this local plan")
			c.Flags().Bool("share-history", false, "enable Git bundle transfer for trusted participants")
		}
		c.Flags().String("lan", "", "private IPv4 address, or off for local hosting")
		c.Flags().StringArray("check", nil, "required command, repeatable, use JSON argv for paths with spaces")
		c.Flags().Bool("rotate-password", false, "set a new enrollment password")
		c.Flags().Bool("no-worker", false, "coordinate only, do not take local implementation tasks")
		c.Flags().Duration("task-timeout", 30*time.Minute, "time limit for each local assignment")
	}
	join := add("join [NAME]", "Connect to a trusted LAN host as a Codex worker", 1, joinCLI)
	join.Args = cobra.MaximumNArgs(1)
	join.Flags().Duration("task-timeout", 30*time.Minute, "time limit for each local assignment")
	join.Flags().StringArray("allow-check", nil, "allow one specific check without a prompt, repeatable")
	add("mcp", "Serve the lead's pact tools over stdio", 0, leadMCP)
	for _, v := range []string{"agents", "tasks", "pause", "resume", "leave", "approvals"} {
		add(v, "Workstation "+v, 0, controlCLI)
	}
	for _, v := range []string{"approve", "reject", "revoke"} {
		add(v+" ID", v+" the specified request or device", 1, controlCLI)
	}
	add("enrollment open|closed", "Allow or suspend new enrollments", 1, controlCLI)
	add("refresh", "Rescan the local worker's tools and account capacity", 0, controlCLI)
	add("message TEXT", "Send a run update, optionally to a specific task or device", 1, controlCLI).Flags().String("to", "", "task or device ID, host for the lead")
	inbox := add("inbox", "Read current run messages visible to this device", 0, controlCLI)
	inbox.Flags().Int64("after", 0, "read after this sequence number")
	inbox.Flags().BoolP("watch", "w", false, "stream new messages until interrupted")
	add("activity", "Show concise live ownership, blockers and current interface previews as JSON", 0, controlCLI)
	add("usage", "Show observed token totals and per-attempt usage as JSON", 0, controlCLI)
	add("recover", "Resume a blocked plan or rerun required checks on its pinned tip", 0, controlCLI)
	add("retry", "Requeue failed and interrupted tasks", 0, controlCLI).Flags().Bool("failed", false, "retry failed and interrupted work only")
	add("reassign TASK", "Transfer an unfinished assignment using its last safe checkpoint", 1, controlCLI).Flags().String("to", "", "available target device ID")
	add("credit DEVICE IDENTITY", "Opt into a Git co-author trailer using Name <email> or - to clear", 2, controlCLI)
	add("history", "Inspect shared project history", 0, controlCLI).Flags().Int64("after", 0, "start after this event sequence")
	join.Flags().String("address", "", "host IP:port when mDNS is unavailable")
	add("run OBJECTIVE", "Start one run on the active host", 1, controlCLI).Flags().String("request-id", "", "idempotent run request ID")
	add("cancel RUN", "Cancel an active run by ID", 1, controlCLI)
	add("stop", "Stop this host and retain its run history", 0, controlCLI)
	st := add("status", "Show agents, assignments and the current or last run", 0, controlCLI)
	st.Flags().Bool("json", false, "emit one JSON snapshot")
	st.Flags().BoolP("watch", "w", false, "refresh the terminal every second")
	add("logs", "Show the latest run's recorded events", 0, controlCLI)
	return root
}
