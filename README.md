# pact — Parallel Agent Coordination Tool

**One prompt. Many agents. One goal.**

pact coordinates a team of Codex laptops over the same private network. One laptop hosts a **workstation** for one Git repository. A single implementation instruction starts a **run**. The host also takes assignments, assembles the results on a local branch and checks that exact revision before review.

This is **1.0.1**. Start with a disposable project and trusted teammates. There is no hosted coordination service, web dashboard or required GitHub integration. Codex inference still goes to the provider on each laptop.

## Install

Download your platform from [GitHub Releases](https://github.com/vishalshetagar/pact/releases/latest). Use the installer from **Assets**. The GitHub source archives contain the source code only.

| Computer | Download | Run |
| --- | --- | --- |
| Windows x64 | `pact-setup-windows-amd64.exe` | Double-click the executable |
| Mac with Apple silicon | `pact-darwin-arm64.tar.gz` | Extract and open `Install Pact.command` |
| Mac with Intel processor | `pact-darwin-amd64.tar.gz` | Extract and open `Install Pact.command` |
| Linux x64 | `pact-linux-amd64.tar.gz` | Extract and run `./install.sh` in the extracted folder |
| Linux ARM64 | `pact-linux-arm64.tar.gz` | Extract and run `./install.sh` in the extracted folder |

The installer adds Pact to your user PATH. No administrator rights or shell alias are required. Fully close and reopen the terminal application, then try these commands.

```sh
pact --help
pact --version
pact demo
pact doctor
```

Windows installs in `%LOCALAPPDATA%\Programs\Pact`. macOS and Linux use `~/.local/bin` and update Bash, Zsh, Fish or POSIX login profiles. Running `pact install` again repairs PATH. Pact signs the checksums for all five downloads. Windows and macOS can still show publisher warnings because these signatures are separate from Authenticode and Apple notarization.

## Update

```sh
pact update --check
pact update
```

Pact reads the latest stable GitHub release and selects the matching OS and CPU. From v1.0.1 onward, Pact checks the Ed25519 signature with its built-in public key, matches the signed version and filename to the GitHub release, then verifies the download size and SHA-256 before replacing the executable. Restart active Pact processes after an upgrade. No source checkout or Go compiler is needed for updates.

While this repository is private, sign into GitHub with an account that can read it to download assets. For updates, Pact uses `GH_TOKEN`, `GITHUB_TOKEN` or an existing `gh auth login` for github.com. A fine-grained token needs only read access to repository contents. You can also rerun a downloaded installer.

### Verify an installer

Download `SHA256SUMS` and `SHA256SUMS.sig` from the same release as the installer. Keep all three files together with their original names. With an already trusted Pact v1.0.1 or newer, run this command, substituting your installer filename.

```sh
pact verify pact-setup-windows-amd64.exe
```

**First install or upgrade from v1.0.0** — v1.0.0 checks GitHub digests only. To verify the first signed download independently, use a trusted copy of [Pact's release public key](internal/distribution/pact-release.pem) with OpenSSL 3. Compare its SHA-256 fingerprint through a trusted channel. The fingerprint below covers the PEM file with LF line endings.

```text
6a33ea52dfa481e25d618fb65e9d2c9acc8abceca3dc8a6f096699989777eac2
```

```sh
openssl dgst -sha256 pact-release.pem
openssl pkeyutl -verify -rawin -pubin -inkey pact-release.pem -in SHA256SUMS -sigfile SHA256SUMS.sig
openssl dgst -sha256 pact-setup-windows-amd64.exe
```

Confirm the signature succeeds and the version at the top of `SHA256SUMS` matches the intended release. Compare the installer hash to its exact filename in that file before running it.

## Prerequisites

The offline demo needs Git and Go. It combines two simulated assignments in a temporary weather repository and runs a real test. The doctor checks Git, Codex login, isolated thread startup, sandboxed command execution and LAN interfaces. It does not submit a model turn.

For real work each laptop needs Git, Codex CLI, its own valid login and the build tools for its assignments. The adapter is tested with Codex CLI 0.180.0 and uses experimental App Server functionality. LAN sessions also require a functioning OS credential store. Use Windows Credential Manager, macOS Keychain or a Linux Secret Service session.

## Run a hackathon workstation

### 1. Lead laptop

Open a terminal in the **target project**. Commit the implementation plan, configure Git author identity and start from a clean branch.

```sh
pact create "Weather MCP" --plan planning/IMPLEMENTATION.md
```

Choose the Wi-Fi adapter, enter a unique workstation password at the hidden prompt and keep the terminal open. In a non-interactive shell the default is local-only. To choose explicitly, use `--lan 192.168.1.25` with your laptop's actual private IPv4 address, or `--lan off` for local use.

- Repeat `--plan` for multiple tracked Markdown documents. `--local-plan docs/PLAN.md` previews an explicitly selected local file and freezes a copy after confirmation. Only select documents the whole team can read. Local imports are retained in workstation storage.
- For a Go project the default check is `go test -count=1 ./...`. For other projects, provide a required check, for example `--check "pytest -q"`. Repeat the flag for multiple checks. Use JSON argv for arguments with spaces. Commands run without shell expansion, in a fresh sandbox with network disabled. Provide offline dependencies and avoid workflows that rely on an existing build directory.
- Use `--no-worker` for a coordinating host. The host still plans from Markdown and verifies results. `--task-timeout 20m` sets an individual laptop's limit. The default is 30 minutes.
- The default transfer shares a Git archive. `--share-history` additionally enables full and incremental Git bundles after confirmation. All reachable history must be safe for every member. History transfer is optional because old commits can contain sensitive or deleted files.

### 2. Each teammate

```sh
pact join "Weather MCP"
```

Omit the name to browse advertised workstations. Enter the password on first enrollment. Confirm the project, provider usage and automatic checks on your own laptop. One grant covers this connection. Declining keeps the device paused. Run `pact resume` locally to authorize work later. No manual prompt per assignment is needed. A teammate does not need a GitHub token or a preexisting clone.

If multicast discovery is blocked, use `pact join "Weather MCP" --address 192.168.1.25:12345` with the address printed by the host. The password and certificate checks still apply. Networks with client isolation may prevent either method from working.

### 3. Start work once

From a second terminal in the lead's repository, check the participants and submit one objective.

```sh
pact agents
pact enrollment closed
pact run "Implement the plan. Use all ready workers and test the combined result."
pact status
```

In an interactive terminal, `s` shows the summary, `a` agents, `t` tasks and `l` activity. Scroll with the arrow keys. Press `q` to leave the viewer. In a script, use `pact status --json` for one snapshot or `pact status --watch` for repeated plain updates. `pact logs` prints the latest run's events. `pact history --after 0` lists up to 60 project messages in sequence. Advance the cursor with the last sequence number.

The host pins HEAD, hashes the plan and validates the task graph. Workers take compatible tasks, receive project handoffs, send messages, publish interfaces and checkpoint edits. Write scopes never overlap in flight. Unavailable or exhausted devices stop receiving assignments. Each account keeps its own limits. Only coarse capacity and tool availability travel to the host.

### 4. Control your device

| Command | Effect |
| --- | --- |
| `pact pause` / `pact resume` | Checkpoint and release local work, or offer the device again. |
| `pact approvals` | Show the exact pending check, task, directory, request ID and expiry. |
| `pact approve ID` / `pact reject ID` | Resolve one local request once. It expires after two minutes. |
| `pact leave` | End participation and remove this worker's membership and local pin on success. Ctrl+C disconnects without forgetting enrollment. |
| `pact revoke DEVICE_ID` | Lead invalidates a device and its active assignment. Close enrollment first if its owner knows the password. |
| `pact enrollment open` | Lead allows new members again. |
| `pact cancel RUN_ID` | Lead stops a run and keeps the existing branch and history. |
| `pact stop` / `pact host "Weather MCP"` | Stop the host or reopen its saved workstation. Add `--rotate-password` when reopening on the LAN to replace the enrollment password. Existing member certificates remain valid until revoked. |

Use `--workstation NAME` to disambiguate worker controls. The owner can preauthorize an exact check by adding `--allow-check "pytest -q"` at join. The default Go check is included in the consent prompt when the host requires it. No agent tool can approve a request. Avoid granting permission for untrusted project scripts.

### 5. Review the result

`review` means the required local checks passed on the final revision. Inspect the reported base, branch, test evidence and any human decisions before merging. The host uses a private Git index, keeps the original checkout intact and never automatically pushes, merges or deploys.

```powershell
$run = (pact status --json | ConvertFrom-Json).run
git diff "$($run.base)...$($run.branch)"
$run.evidence
```

A failing suite can schedule up to two bounded repairs. A blocked run includes the reason. Review its existing branch before starting over. A new run starts from the current clean HEAD. Use `--request-id ID` to safely retry a start request. Workers reconnect to the pinned host after a brief interruption. After a host restart, old assignments are invalidated and workers can continue from accepted checkpoints. A network with blocked discovery may require a new manual join with the current address.

## Start from Codex instead

Use `pact mcp` as an optional **stdio** MCP server in the lead's repository. It expects a running local host. For a trusted project's `.codex/config.toml`, use absolute paths appropriate for your machine.

```toml
[mcp_servers.pact]
command = 'D:\pact\bin\pact.exe'
args = ["mcp"]
cwd = 'D:\projects\weather-mcp'
```

Keep a machine-specific `.codex/config.toml` outside the Git snapshot, for example by listing it in `.git/info/exclude`. Open an interactive Codex session with that project configuration and say **“Use pact to implement the plan across all available devices.”** The lead tools are `start_run`, `get_run_status` and `list_blockers`. The host grants worker tools separately inside isolated Codex threads. Workers never receive the lead's control credentials.

## Explicit JSON plans

A single tracked JSON plan skips the planning model call. This example assigns two independent changes and one dependent verification task.

```json
{
  "tasks": [
    {"id":"units","goal":"Add Celsius to Fahrenheit conversion","paths":["units.go"],"needs":[]},
    {"id":"range","goal":"Validate latitude","paths":["range.go"],"needs":[]},
    {"id":"test","goal":"Check both weather functions together","paths":[],"needs":["units","range"],"tools":["go"],"checks":["go test -count=1 ./..."]}
  ]
}
```

Write paths are exact project-relative files or directories without trailing slashes or globs. Empty paths mean verification only. `tools` names required local executables. `checks` describes acceptance criteria for the agent. Only host-configured `--check` commands form the independent final gate. Plan text cannot grant extra permissions.

## Boundaries and recovery

- A workstation is a trusted project group. Review the repository for credentials before sharing. Use an isolated VM for unfamiliar code. The project file tools restrict writes, and the Codex sandbox limits checks, but sandboxed processes can read files permitted by the operating system. Avoid using sensitive personal machines for untrusted builds.
- Enrollment uses OPAQUE and binds the exchange to both TLS identities. Session traffic uses certificate-authenticated WebSockets. Host and worker private keys live in the OS credential store. A changed host identity fails closed. The [OPAQUE library](https://github.com/bytemare/opaque) and this integration have no independent security audit that this project can attest to.
- Local controls use a per-user Windows named pipe or Unix socket. SQLite stores workstation state, approvals, attempts, notes and checkpoints in the user's configuration directory under `pact`. `PACT_HOME` overrides that location. Protect this directory like the source repository.
- One active run per repository, one task per laptop, up to 64 initial tasks. The default archive supports 3,000 regular files and 12 MiB. Symlinks, submodules, Git LFS, executable-mode changes and projects containing tracked `.env`, `.env.*` or `.codex` paths are outside the supported project format. New files use ordinary non-executable mode. Bundles are limited to 12 MiB.
- No hosted coordination or automatic host failover. Snapshots and checkpoints are bounded transfers. On an interrupted frame sequence, reconnect and retry the artifact from the beginning. The last acknowledged checkpoint is the recovery point.
- Providers, models, network discovery and OS sandboxes vary by machine. The release has been exercised on Windows with authenticated loopback devices and an installed Codex CLI using a local test provider. Real multi-laptop inference and native macOS and Linux execution still require field verification.

## Source layout

| Path | Responsibility |
| --- | --- |
| `cmd/pact/` | Executable entry point and interrupt handling |
| `internal/app/` | CLI commands, workstation lifecycle, worker sessions and integration |
| `internal/project/` | Task graph, scheduling, leases, file scopes and shared data types |
| `internal/agent/codex/` | Codex App Server, response schemas, sandbox checks and process cleanup |
| `internal/repository/` | Git snapshots, bundles, scoped edits and candidate commits |
| `internal/storage/` | SQLite migrations, transactional run state and recovery data |
| `internal/discovery/`, `internal/pairing/`, `internal/transport/` | LAN discovery, device identities, message framing and local sockets |
| `internal/tui/`, `internal/mcpbridge/` | Terminal status views and local MCP tools |
| `internal/distribution/` | User installation, PATH setup and verified GitHub updates |
| `internal/demo/`, `internal/buildinfo/` | Disposable example project and shared version |
| `scripts/`, `.github/workflows/` | Release builds and continuous integration |

See [Contributing](CONTRIBUTING.md) for the concurrency rules, upgrade procedure and release checks.

## Build and test

From source, use Go 1.26.3 or newer. Run `go run ./cmd/pact install` to install the CLI for your user.

```powershell
go mod verify
go mod tidy -diff
go vet ./...
go test -count=1 ./...
go test -race -count=1 ./...
$env:PACT_TEST_CODEX = '1'
go test -count=1 -run 'TestLiveSandbox|TestCodexLocalProvider|TestInstalledPipeline' ./...
Remove-Item Env:PACT_TEST_CODEX
./scripts/release.ps1
```

The opt-in tests start the local CLI, inspect coarse limits, run a disposable sandbox test and exercise a full planning, editing and integration run against a deterministic local provider. They do not request paid model inference. The release script writes all five installers and `SHA256SUMS` under `bin/release/`. Check hashes after transferring artifacts. On Unix, set executable permission if needed.
