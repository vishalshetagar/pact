# Pact user guide

[Quickstart](README.md#run-with-a-team) · [Plans and checks](#plans-and-checks) · [Device controls](#device-controls) · [Review and recovery](#review-and-recovery) · [Security and limits](#security-and-limits)

## Installation and verification

Download an installer from [GitHub Releases](https://github.com/vishalshetagar/pact/releases/latest). Windows installs Pact in `%LOCALAPPDATA%\Programs\Pact`. macOS and Linux use `~/.local/bin`. The installer configures Bash, Zsh, Fish, or a POSIX login profile. If your terminal cannot find Pact, close the entire terminal application and reopen it. Running the installer again repairs the PATH entry.

### Verify an installer

Pact v1.0.1 introduced signed checksums for the Windows executable and all four Unix archives. The signature covers the release version, filenames, and SHA-256 digests. Windows and macOS may still show publisher warnings because Authenticode and Apple notarization are separate processes.

Download `SHA256SUMS` and `SHA256SUMS.sig` from the same release as the installer. Keep all three files together with their original names. With a trusted copy of Pact v1.0.1 or later, run the following command with your download's filename.

```sh
pact verify pact-setup-windows-amd64.exe
```

For a first installation, or when upgrading from v1.0.0, you can verify the download independently using OpenSSL 3. Start with a trusted copy of [Pact's public key](internal/distribution/pact-release.pem). The SHA-256 fingerprint of the PEM file with LF line endings is

```text
6a33ea52dfa481e25d618fb65e9d2c9acc8abceca3dc8a6f096699989777eac2
```

```sh
openssl dgst -sha256 pact-release.pem
openssl pkeyutl -verify -rawin -pubin -inkey pact-release.pem -in SHA256SUMS -sigfile SHA256SUMS.sig
openssl dgst -sha256 pact-setup-windows-amd64.exe
```

Check the key fingerprint through a trusted channel. Confirm the signature succeeds, the version at the top of `SHA256SUMS` is the one you intended to install, and the file hash matches the entry for the exact filename.

### Updates

`pact update --check` checks for a newer stable version. `pact update` downloads the right build for the current OS and processor. From v1.0.1 onward, both commands verify the signature of an available upgrade. Before replacing the executable, Pact also checks the downloaded size and hash. The v1.0.0 updater checks GitHub's digest only.

Public downloads work without signing in. Pact can also use `GH_TOKEN`, `GITHUB_TOKEN`, or an existing GitHub CLI login. If a configured token has expired, refresh it or remove it from the environment.

## Prepare the workstation

Run `pact doctor` on each participating laptop. It checks Git, Codex login, isolated thread startup, sandboxed execution, and LAN interfaces without submitting a model turn. The adapter uses experimental App Server features and has been tested with Codex CLI 0.180.0.

Use Windows Credential Manager, macOS Keychain, or a Linux Secret Service session for device credentials. Each laptop needs the tools required by its assigned tasks. Every participant uses their own provider account and usage limits.

The lead initializes a workstation from a clean Git repository with a configured author identity. A workstation stores settings for one project. Each `pact run` starts a new objective from the current committed revision.

### Network and enrollment

- Use `pact create "Weather MCP" --plan planning/IMPLEMENTATION.md` on the lead laptop. Select the network adapter and set a unique password of 10–72 bytes.
- To select an interface explicitly, add `--lan 192.168.1.25` with your actual private IPv4 address. Use `--lan off` for local operation. Non-interactive shells default to local operation.
- Teammates can browse with `pact join` or use `pact join "Weather MCP"`. On first enrollment, enter the password. Each device owner reviews the project and authorizes automatic checks for that connection. Declining leaves the worker paused.
- If discovery fails, use `pact join "Weather MCP" --address 192.168.1.25:12345` with the address printed by the host. Client isolation on guest Wi-Fi can prevent even direct connections.
- Once everyone has joined, the lead can run `pact enrollment closed`. Use `pact enrollment open` to admit new devices later.

## Plans and checks

The lead chooses the plan when creating the workstation. The host pins the revision and hashes the plan for each run.

| Option | Behavior |
| --- | --- |
| `--plan PATH` | Read a tracked Markdown file. Repeat for multiple documents, or specify one JSON plan. |
| `--local-plan PATH` | Preview and confirm a local file under the repository. The workstation retains a frozen copy and shares it with workers and their model providers. |
| `--check COMMAND` | Require a check on the assembled revision. Repeat for multiple checks. A project with a root `go.mod` defaults to `go test -count=1 ./...`. Other projects need an explicit check. |
| `--no-worker` | Let the host coordinate, plan, and verify without taking implementation tasks. |
| `--task-timeout 20m` | Set a device's per-task time limit on `create`, `host`, or `join`. The default is 30 minutes. |
| `--share-history` | After confirmation, share Git bundles with all history reachable from the run commit. The default transfer is a snapshot. |

Required commands run in fresh sandboxes with networking disabled. Provide offline dependencies. Pact passes arguments directly to the executable without shell expansion. For arguments containing spaces, supply a JSON array such as `--check '["pytest","tests/weather api"]'`.

### Explicit JSON plans

A single tracked JSON plan skips the planning model call. Save this example as `planning/plan.json` and pass `--plan planning/plan.json` when creating the workstation. The first two tasks can run concurrently. The third waits for both.

```json
{
  "tasks": [
    {
      "id": "units",
      "goal": "Add Celsius to Fahrenheit conversion",
      "paths": ["units.go"],
      "needs": []
    },
    {
      "id": "range",
      "goal": "Validate latitude",
      "paths": ["range.go"],
      "needs": []
    },
    {
      "id": "test",
      "goal": "Check both weather functions together",
      "paths": [],
      "needs": ["units", "range"],
      "tools": ["go"],
      "checks": ["go test -count=1 ./..."]
    }
  ]
}
```

Write paths are exact project-relative files or directories without trailing slashes or globs. Empty paths mean verification only. `tools` lists required executables. `checks` describes acceptance criteria for the agent. The host's `--check` commands determine whether the integrated revision passes. A plan cannot authorize additional commands.

## Start from Codex

Use matching Pact 1.1 builds on the host and joined laptops. Install the lead skill with `pact install-skill`. From a source checkout, run `go run ./cmd/pact install-skill`. The directory [skills/pact](skills/pact) is also a standalone Codex skill. The installer copies it to `$CODEX_HOME/skills/pact` or `~/.codex/skills/pact`. An identical copy is safe to reinstall. Back up or move a customized copy before replacing it.

Start a new Codex session in the project and ask “Use $pact to coordinate the implementation plan across the available devices. Have each owner publish shared interfaces early, flag decisions for me, and verify the assembled result.” For a read-only check, ask “Use $pact to tell me what each device is editing and where we are blocked.”

The skill works with the CLI. Every Pact worker receives the bundled worker protocol in its isolated task, even without the skill installed on that laptop.

The lead can use `pact mcp` as an optional stdio MCP server. Start the workstation first. In a trusted project's `.codex/config.toml`, set absolute paths for your machine.

```toml
[mcp_servers.pact]
command = '/Users/alex/.local/bin/pact'
args = ["mcp"]
cwd = '/Users/alex/projects/weather-mcp'
```

Keep this machine-specific configuration outside the Git snapshot. For example, add `.codex/config.toml` to `.git/info/exclude` before creating the file.

The lead tools are `start_run`, `get_activity`, `get_run_status`, `list_blockers`, `read_messages`, `send_message` and `get_usage`. Starting a run spends provider usage. Only the local lead CLI can retry, reassign, credit a device or change workstation settings.

## Live coordination

Follow the current run from a second terminal on either device. Use the task IDs and device names shown by `pact status --json`.

```sh
pact activity
pact message "Which event shape will you publish? Leave ui/ to the panel task." --to rules
pact message "The integration test depends on both tasks."
pact inbox --watch
```

- `pact activity` shows connected devices, unfinished assignments and the latest published interface previews. For the full text of an interface, use `pact inbox --after N` with N one less than its sequence number.
- Use `--to host` for the lead, a device ID for a laptop or a task ID for its current owner. Omit `--to` to broadcast. Task messages are available to replacement owners. Use `--to task:ID` when the task name matches a device or the reserved name `host`. A message is project data and cannot change file permissions or grant command approval.
- `pact inbox --after N` reads up to 60 visible notes for the current run. Use the last `seq` to continue. The lead can use `pact history` for a longer audit across runs, including handoffs and manual checkpoints. Private messages stay scoped to participants. The host stores the project database.
- Workers use `list_active_work` and `report_progress` to coordinate ownership and `send_message` for questions. They can `publish_contract` with a stable topic such as `cut-event`, `record_decision`, `report_blocker` or `notify_lead`. The host rejects outdated submissions until the new agreement has been seen. Check the inbox for notices.
- Workers start with a plan excerpt, direct prerequisite previews, recent communication and the current interface for each publishing task and topic. They can request more with `read_plan`, `read_handoff`, `get_task_context` and `read_messages`. Automatic checkpoints track file changes separately. Incoming messages can ride along on tool results approximately every 12 seconds during active work. A worker waiting on model output or a long check sees them on its next tool call.
- Schedule independent paths together. A laptop that is the sole match for a ready tool requirement gets priority for that task. The host runs all mandatory checks. When a matching, locally approved check lacks its executable on an implementation laptop, the worker can report it as deferred and finish its edits. A deferred check has no passing evidence. A failed check or unfinished task must be reported. Verification-only work that lacks the tool can move to a capable device.
- `pact usage` reports observed input, cached and uncached input, output, reasoning and total tokens by device and thread attempt, including planner calls. Cached input and reasoning already count toward input and output. Missing reports are unknown. The timing fields measure milliseconds with at least one lease (`busy_ms`), two or more leases (`parallel_ms`) and the sum across workers (`worker_ms`). These include preparation and waiting. Compare similar runs before drawing conclusions about speed or cost.

## Device controls

Use another terminal while the host or join session stays open. Add `--workstation NAME` to select a particular workstation.

| Command | Effect |
| --- | --- |
| `pact pause` / `pact resume` | Request a checkpoint and release local work, or offer this device again. |
| `pact refresh` | Rescan this device’s tools and refresh its capacity. The worker also checks periodically. Windows workers recognize Go under Program Files even if their original PATH predates installation. For other new PATH entries, reopen the terminal and reconnect. |
| `pact approvals` | Inspect pending commands, directories, request IDs, and expiry times. |
| `pact approve ID` / `pact reject ID` | Resolve a one-time local request. Each expires after two minutes. |
| `pact leave` | Disconnect and forget membership after a successful departure. Ctrl+C disconnects but keeps enrollment. |
| `pact revoke DEVICE_ID` | Remove a device and invalidate its assignment. Close enrollment first if its owner knows the password. |
| `pact reassign TASK --to DEVICE` | Queue unfinished work for a connected, capable device and invalidate the previous lease. An accepted checkpoint is restored if its source files still match. |
| `pact retry --failed` | Requeue failed and interrupted tasks after resolving their cause. Keep integrated commits and independent work. |
| `pact recover` | Resume a blocked plan or rerun required checks on its saved integration commit. The pinned plan, branch tip and required checks must still match. |
| `pact credit DEVICE "Name <email>"` | Set a trusted Git co-author for future commits from that device. Use `-` as the identity to clear it. |
| `pact cancel RUN_ID` | Stop the run and retain the branch and history. |
| `pact stop` | Stop the host while preserving workstation state. |
| `pact host "Weather MCP"` | Reopen a saved workstation. Add `--rotate-password` on the LAN to replace the enrollment password. Revoke existing certificates individually. |

At join time, `--allow-check "pytest -q"` preauthorizes an exact command. When the host requires the default Go check, the consent prompt includes it unless you supply your own allowlist. Only a device owner can approve additional requests.

## Review and recovery

Use `pact agents` to list devices and `pact status` to inspect the run. The interactive view uses `s` for summary, `a` for agents, `t` for tasks, and `l` for activity. Scroll with the arrow keys and exit with `q`.

- `pact status --json` returns a snapshot for scripts. `pact status --watch` refreshes the display.
- `pact logs` prints run events. `pact history --after 0` returns up to 60 messages. Use the last sequence number as the next cursor.
- `pact run "Implement the plan" --request-id ID` lets you retry a start request with the same ID.

When status reaches `review`, inspect the branch and test evidence. In PowerShell, run

```powershell
$run = (pact status --json | ConvertFrom-Json).run
git diff "$($run.base)...$($run.branch)"
$run.evidence
```

The host creates integration commits with its Git identity and includes the task and device in the subject. A joined laptop submits a patch. It does not independently push to GitHub. When a contributor supplies a trusted identity, the lead can use `pact credit` before integration to include a `Co-authored-by` trailer. Publishing is a separate decision.

An ordinary task failure lets unrelated work finish. Dependent tasks wait. Inspect `retry`, `waiting`, reported progress, changed files and the latest checkpoint before reassigning or retrying. An invalid patch or unsafe integration can still stop the run immediately. A failing suite can trigger up to two repair tasks. Fix infrastructure errors before using `pact recover`. If planning never produced tasks or a branch changed outside Pact, inspect the repository before starting a new run.

After a connection interruption, workers try to reconnect to the pinned host. If discovery is blocked, rejoin with the current address. Reopening a host invalidates old leases. A worker can resume from the last accepted checkpoint if the affected files still match. Pact has no automatic host failover.

## Security and limits

- Invite only trusted teammates. Review the repository, plan, and any shared history for sensitive data. Historical commits can include deleted secrets. A sandboxed process can still read files allowed by the OS. Use an isolated machine for unfamiliar code.
- Enrollment binds an [OPAQUE](https://github.com/bytemare/opaque) password exchange to both TLS identities. Sessions use certificate-authenticated WebSockets. Pact rejects a changed host identity. This integration has not been independently audited.
- Local controls use a per-user named pipe on Windows or a Unix socket. SQLite stores state, approvals, attempts, notes, and checkpoints in the user's configuration directory under `pact`. `PACT_HOME` overrides that location. Protect it like the source repository.
- Pact supports one active run per repository, one task per laptop, and up to 64 initial tasks. Archives are limited to 3,000 regular files and 12 MiB. Bundles are limited to 12 MiB.
- Symlinks, submodules, Git LFS, executable-mode changes, and tracked `.env`, `.env.*`, or `.codex` paths are outside the supported project format. New files are non-executable.
