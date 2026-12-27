# Pact

**Parallel Agent Coordination Tool** · Run one implementation plan across multiple laptops with Codex CLI.

[![CI](https://github.com/vishalshetagar/pact/actions/workflows/test.yml/badge.svg?branch=master)](https://github.com/vishalshetagar/pact/actions/workflows/test.yml)
[Latest release](https://github.com/vishalshetagar/pact/releases/latest) · [User guide](GUIDE.md) · [Contributing](CONTRIBUTING.md) · [License](LICENSE)

One laptop hosts a **workstation** for a Git repository. Teammates join over the local network and authorize their own devices. The lead starts a **run** with one command. Pact assigns independent tasks to available workers, combines the edits on a local Git branch, and runs the project's checks before review.

The lead's checkout stays untouched. Teammates can join without cloning the repository. Coordination stays on the host, while each laptop uses its own Codex login, model provider, and usage limits.

## Install

Choose a download from the latest [GitHub release](https://github.com/vishalshetagar/pact/releases/latest). Downloads and updates are public. No GitHub account or access token is required.

| Platform | Download | Install |
| --- | --- | --- |
| Windows x64 | [Setup executable](https://github.com/vishalshetagar/pact/releases/latest/download/pact-setup-windows-amd64.exe) | Double-click the installer. |
| macOS | [Apple silicon](https://github.com/vishalshetagar/pact/releases/latest/download/pact-darwin-arm64.tar.gz) · [Intel](https://github.com/vishalshetagar/pact/releases/latest/download/pact-darwin-amd64.tar.gz) | Extract the archive and open `Install Pact.command`. |
| Linux | [x64](https://github.com/vishalshetagar/pact/releases/latest/download/pact-linux-amd64.tar.gz) · [ARM64](https://github.com/vishalshetagar/pact/releases/latest/download/pact-linux-arm64.tar.gz) | Extract the archive and run `./install.sh` in the extracted folder. |

The installer adds `pact` to your user PATH. Close and reopen your terminal application, then run `pact --help`. See [installation and verification](GUIDE.md#installation-and-verification) for signing details and shell support.

## Try it locally

With Git and Go installed, run the offline demo. It uses two simulated workers in a temporary repository and runs a real Go test. It makes no model calls.

```sh
pact demo
```

## Run with a team

Each laptop needs Git, an authenticated Codex CLI, an OS credential store, and the build tools for its tasks. Connect to the same trusted network and run `pact doctor` on each device.

### 1. Host the project

On the lead laptop, open a clean Git repository with a committed plan. This example uses a Go project with the plan in `planning/IMPLEMENTATION.md`.

```sh
pact create "Weather MCP" --plan planning/IMPLEMENTATION.md
```

Choose the network adapter, set a workstation password, and leave this terminal open. For Go projects, the default check is `go test -count=1 ./...`. For other projects, add a check such as `--check "pytest -q"`.

> **Before sharing** — Workers receive a snapshot of the repository and the plan. Review them for secrets and confirm the team can share them with its model providers. Git history is opt-in.

### 2. Join from each teammate's laptop

```sh
pact join "Weather MCP"
```

Enter the password on first connection. Review the project and proposed checks, then authorize the laptop to take assignments. Leave the session running. Use `pact pause` from a second terminal to pause participation.

### 3. Start the run and review the result

In another terminal in the lead's repository, confirm the expected workers have joined, close enrollment, and start the run.

```sh
pact agents
pact enrollment closed
pact run "Implement the weather plan and test the combined changes."
pact status
```

Pact keeps tasks with overlapping write paths separate. When the run reaches `review`, inspect the integration branch and test evidence before merging. Pact never pushes, merges, or deploys automatically.

[Choose a plan](GUIDE.md#plans-and-checks) · [Start from Codex](GUIDE.md#start-from-codex) · [Manage devices](GUIDE.md#device-controls) · [Recover a run](GUIDE.md#review-and-recovery)

## Update

```sh
pact update --check
pact update
```

Pact v1.0.1 and later verify a signed checksum manifest before installing an update. Restart running Pact processes to use the new version.

## Build from source

With [Go 1.26.3 or newer](go.mod) and Git installed, run these commands from the repository root.

```sh
go build -o bin/ ./cmd/pact
go test ./...
```

To install for your user, run `go run ./cmd/pact install`. See [Contributing](CONTRIBUTING.md) for the package map, integration tests, and release process.

## License

Pact is **source-available** under the [Pact Source-Available License 1.0 (No AI Training)](LICENSE). You may use, modify, fork, and redistribute Pact, including commercially, with attribution and the license intact.

AI-assisted development is allowed. Using Pact's code or documentation as model training data, including for fine-tuning or distillation, is prohibited. The license does not apply to independent projects simply because you use Pact to build them.
