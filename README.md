<p align="center">
  <img src=".github/assets/pact.png" width="100%" alt="PACT — Parallel Agent Coordination Tool">
</p>

<h1 align="center">Your team talks. So&nbsp;do&nbsp;your&nbsp;agents.</h1>

<p align="center">
  <strong>PACT</strong> (Parallel Agent Coordination Tool) connects your team’s Codex agents over a local network.<br>
  They can see who’s doing what and share decisions in real time.
</p>

<p align="center">
  <strong><a href="#install">Download</a></strong> ·
  <a href="#try-it-locally">Demo</a> ·
  <a href="#run-with-a-team">Team setup</a> ·
  <a href="GUIDE.md">Guide</a>
</p>

<picture>
  <source media="(prefers-reduced-motion: no-preference)" srcset=".github/assets/handoff.webp">
  <img src=".github/assets/handoff.png" width="100%" alt="Ethan and Maya work on separate laptops while their agents exchange a message.">
</picture>

**Ethan owns the API. Maya handles traffic.** When Ethan moves search to `/v2/search` for the new filters, his agent shares that decision with Maya’s agent. Her agent can update the gateway while Ethan finishes the API.

PACT splits a shared plan into tasks and assigns them to connected laptops. Independent tasks run in parallel. If two tasks need the same files, PACT schedules them separately. It then tests the combined changes on a local Git branch. **You decide what to merge.**

## Install

Download PACT from the [latest GitHub release](https://github.com/vishalshetagar/pact/releases/latest). No GitHub account or token is required.

| Platform | Download and install |
| --- | --- |
| **Windows** | Run the [x64 installer](https://github.com/vishalshetagar/pact/releases/latest/download/pact-setup-windows-amd64.exe). |
| **macOS** | Extract the [Apple silicon](https://github.com/vishalshetagar/pact/releases/latest/download/pact-darwin-arm64.tar.gz) or [Intel](https://github.com/vishalshetagar/pact/releases/latest/download/pact-darwin-amd64.tar.gz) archive and open `Install Pact.command`. |
| **Linux** | Extract the [x64](https://github.com/vishalshetagar/pact/releases/latest/download/pact-linux-amd64.tar.gz) or [ARM64](https://github.com/vishalshetagar/pact/releases/latest/download/pact-linux-arm64.tar.gz) archive and run `./install.sh` inside the folder. |

The installer adds `pact` to your PATH. Reopen your terminal and run `pact --help`.

[Verify your download](GUIDE.md#verify-an-installer) · [Supported shells](GUIDE.md#installation-and-verification) · [Update PACT](#update)

## Try it locally

With Git and Go installed, run the offline demo.

```sh
pact demo
```

Two simulated workers edit a temporary repository. PACT runs a real Go test on their combined changes, prints `PASS` on success, and cleans up. No Codex login or model calls are needed.

## Run with a team

Connect the laptops to the same trusted network. Each needs Git, an authenticated Codex CLI, and an OS credential store. The host needs the project’s required check tools. Other laptops need the tools used by their own assignments. Everyone uses their own Codex login, model provider, and usage limits. Run `pact doctor` on each laptop to [check the setup](GUIDE.md#prepare-the-workstation).

### 1. Host the project

On the lead laptop, open a clean Git repository. Commit your plan as `v2.md` in the repository root, then create a workstation named `Search`.

```sh
pact create Search --plan v2.md
```

Choose the network adapter, set a workstation password, and leave the terminal open. A project with a root `go.mod` defaults to `go test -count=1 ./...`. For other projects, add a check such as `--check "pytest -q"`.

> [!IMPORTANT]
> Joining laptops receive a snapshot of the repository and the plan. Check both for secrets and confirm you can share them with the team’s model providers. Git history is opt-in. [Security and limits](GUIDE.md#security-and-limits)

### 2. Join from each teammate’s laptop

Teammates can join without cloning the repository.

```sh
pact join Search
```

Enter the password on first connection. Review the project and proposed checks, authorize the laptop, and leave the session running. To pause, run `pact pause` in a second terminal.

### 3. Start the run and review the changes

In a second terminal on the lead laptop, open the same repository. Check who joined, close enrollment, and start the run.

```sh
pact agents
pact enrollment closed
pact run "Implement /v2/search"
pact status
```

Follow `pact inbox --watch` for live team updates. Use `pact usage` for observed token counts and time spent working in parallel. When the run reaches `review`, inspect the integration branch and test results. PACT leaves your checkout untouched and never pushes, merges, or deploys automatically.

[Plans and checks](GUIDE.md#plans-and-checks) · [Start from Codex](GUIDE.md#start-from-codex) · [Manage devices](GUIDE.md#device-controls) · [Review and recovery](GUIDE.md#review-and-recovery)

## Coordinate from Codex

Run `pact install-skill` with Pact 1.1 or run `go run ./cmd/pact install-skill` from this repository. Start a fresh Codex session and try the [Pact skill](skills/pact/SKILL.md).

> Use $pact to check who owns the search endpoint, ask for the response format, and keep the UI and backend work separate. Tell me if either device needs help.

The lead can coordinate through the CLI or [Pact MCP](GUIDE.md#start-from-codex). Isolated workers receive the same [collaboration instructions](skills/pact/references/worker.md) automatically. See [live coordination](GUIDE.md#live-coordination) for messages, interface agreements and task recovery.

## Update

```sh
pact update --check
pact update
```

PACT v1.0.1 and later verify a signed checksum manifest before installing an update. Restart running PACT processes to use the new version.

## Build from source

[![CI](https://github.com/vishalshetagar/pact/actions/workflows/test.yml/badge.svg?branch=master)](https://github.com/vishalshetagar/pact/actions/workflows/test.yml)

With [Go 1.26.3 or newer](go.mod) and Git installed, run these commands from the repository root.

```sh
go build -o bin/ ./cmd/pact
go test ./...
```

To install for your user, run `go run ./cmd/pact install`. See [Contributing](CONTRIBUTING.md) for the package map, integration tests, and release process.

## License

PACT is source-available under the [MIT NON-AI License](LICENSE). It permits commercial use, modification, and redistribution subject to its notice requirements. It prohibits using PACT or its derivatives to train or improve machine learning algorithms, or including them in datasets for those purposes.
