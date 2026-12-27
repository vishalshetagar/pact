# Working on Pact

Start with the [package map](README.md#source-layout). Keep the executable thin and put tests next to the code they exercise. Use `internal/app` for tests that cross package boundaries, including workstation startup, authenticated peers, recovery and integration.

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

The race detector needs a compatible native compiler. Run the [installed Codex tests](README.md#build-and-test) after changing the App Server adapter, its embedded schemas or sandbox commands. Keep provider fixtures local. A passing mock test cannot establish compatibility with a new live provider.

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
3. Update `internal/buildinfo/version.go` and the README together. Run `./scripts/release.ps1` from PowerShell. Verify each binary against `bin/release/SHA256SUMS` before distribution. Publish all five platform assets and the checksum manifest together under a stable `vX.Y.Z` tag matching the binary version.

Keep local plans under the ignored `docs/` directory. Publish user-facing behavior and compatibility changes in the README.
