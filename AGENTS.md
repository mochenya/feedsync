# feedsync

## Build and test

Run from the repository root with the Go version in [go.mod](go.mod).

| Task | Command | When to use |
| --- | --- | --- |
| Build the CLI | `go build ./cmd/feedsync` | Local smoke tests |
| Check Go code | `go vet ./...` | Static analysis |
| Run native tests | `go test ./...` | CLI and platform-specific behavior |
| Check for races | `go test -race ./...` | Sync or storage changes on Linux |

The Linux suite uses temporary SQLite databases, loopback HTTP and a separate
process competing for a feed lock. Use a disposable `--db` for manual examples
to avoid writing to the user's archive.

## CLI and documentation

Keep `query` and `show` offline. Reserve stdout for parseable results and
send diagnostics to stderr.

**Update affected documentation in the same change** when a CLI change
alters how users or agents install, configure, invoke or automate feedsync.

| Change | Update |
| --- | --- |
| Commands, flags, defaults, exit codes, fields or output budgets | [CLI contract](docs/cli.md) and affected integration examples |
| Installation, upgrades or common workflows | [README](README.md) and [agent skill](skills/feedsync/SKILL.md) examples |
| Breaking changes or changes to established workflows | [Changelog](CHANGELOG.md) under `Unreleased`, including what callers must change |

Use English for Go doc comments, CLI messages and Conventional Commit subjects.
Keep architecture notes in Chinese.

## Sync and storage contracts

- In `internal/app`, re-read the feed revision after acquiring its file lock.
  Waiting processes reuse committed results, including failures.
- In `internal/sqlite`, commit entries and HTTP validators together. Advancing
  an ETag after a failed write can hide missing articles behind a later 304.
  Keep HTTP, parsing and retry delays outside the write transaction.
- Preserve entry IDs and first-seen times on edits. Callers checkpoint IDs
  externally. Schema changes need a migration for existing databases.

## Further guidance

- [Architecture and concurrency](docs/design.md)
- [Release preparation and version checks](docs/releasing.md)
