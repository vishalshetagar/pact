# Working on Pact

Keep the executable thin and put tests next to the code they exercise. Use `internal/app` for tests that cross package boundaries, including workstation startup, authenticated peers, recovery and integration.

## Contribution license

By submitting a contribution, you agree to provide it under the [Pact Source-Available License 1.0 (No AI Training)](LICENSE). Submit only material you have the right to license. AI-assisted contributions are welcome. When sharing Pact source or documentation with a tool, use a provider and settings that exclude those inputs from training.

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

## Development checks

Use the Go toolchain specified in `go.mod` and a Git installation on PATH. The default suite creates disposable repositories and uses loopback connections. It needs no paid inference.

```sh
gofmt -w cmd internal scripts/package
go mod tidy -diff
go mod verify
go vet ./...
go test -count=1 -timeout=6m ./...
go test -race -count=1 -timeout=8m ./...
go run ./cmd/pact demo
```

The race detector needs a compatible native compiler. Run the installed Codex tests below after changing the App Server adapter, its embedded schemas or sandbox commands. Keep provider fixtures local. A passing mock test cannot establish compatibility with a new live provider.

### Installed Codex tests

The opt-in suite checks the local App Server, sandboxed execution, and planning through integration against a deterministic local provider. On macOS and Linux, run

```sh
PACT_TEST_CODEX=1 go test -count=1 -timeout=6m ./...
```

In PowerShell, run

```powershell
$env:PACT_TEST_CODEX = '1'
try {
    go test -count=1 -timeout=6m ./...
} finally {
    Remove-Item Env:PACT_TEST_CODEX
}
```

## Workstation invariants

- Keep project scheduling independent of SQLite, networking and terminal rendering. Preserve dependency order, tool requirements, exclusive write paths and one active lease per worker.
- The host reserves an assignment under `Host.mu`. Prepare its files after releasing the lock. Recheck the run and lease before handing files to a worker. At most four file preparations run at once. More workers can execute tasks concurrently.
- Acquire `integrateMu` before `mu` when both are needed. Build a candidate in a private Git index with `mu` released. Revalidate the lease, contract revision and branch tip before recording the journal and advancing the integration ref. Keep the owner's checkout and index untouched.
- Respect local approvals and scope checks on both ends of the connection. Keep credentials, connection tokens and private task messages out of public status output and logs.
- Keep protocol changes backward compatible or introduce an explicit version boundary. Exercise an old or incompatible peer, reconnects and retries before release.

## Storage changes

Store each new migration in `internal/storage/migrations/` and register it in `migrate.go` in ascending version order. Preserve previously shipped SQL files. Add a test that opens an older database, checks existing data and opens the upgraded database again. Keep the refusal to open newer schemas.

Before deploying an upgrade, stop Pact on the affected machine and back up its private state directory and Git repository. Keep the backup protected. The OS credential store is separate. For rollback, restore the pre-upgrade state with its matching binary and Git refs. Never lower `user_version` by hand.

## Release checks

1. Run the checks above and confirm the Windows, macOS and Linux CI jobs pass. Native execution is required to validate platform-specific sockets, child process cleanup and credential storage.
2. On a trusted LAN, pair two physical machines, launch a disposable run, pause a worker and verify reassignment. Restart the host, reconnect, and verify the final branch and check evidence.
3. Bump `internal/buildinfo/version.go` and update the user guide for any behavior changes. Use `go run ./scripts/package` to build unsigned test assets in `bin/release/`. The first line of `SHA256SUMS` binds the hashes to the release tag.
4. Push to `master`. When native tests and packaging pass for a new version, the `signed-release` job validates the five assets, signs the manifest and verifies the signature before creating a GitHub draft. Review the draft, target commit and release notes, then publish it. Rerun the workflow from `master` if required. Existing versions are skipped.
5. Verify a downloaded installer using a trusted Pact binary and check that `pact update --check` identifies the release from an older signed client.

The `pact-release` GitHub environment is restricted to `master`. Its `PACT_SIGNING_KEY` secret holds a base64-encoded PKCS#8 Ed25519 private key. Never print the secret, put it in a repository file or expose it to tests and pull requests. Treat changes to the release workflow and the default branch as privileged. The public verification key is `internal/distribution/pact-release.pem`. For planned rotation, ship a transition version that trusts the next key while signing it with the existing one.

Keep local plans under the ignored `docs/` directory. Keep the [quickstart](README.md) short and document detailed behavior and limits in the [user guide](GUIDE.md).
