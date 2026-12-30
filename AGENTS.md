# feedsync

## Contracts

- Keep `query` and `show` offline. Preserve stdout as a parseable result.
  Update [the CLI contract](docs/cli.md) and integration examples when flags,
  exit codes, fields or output budgets change.
- In `internal/app`, re-read the feed revision after acquiring its file lock.
  Waiting processes reuse committed results, including failures.
- In `internal/sqlite`, commit entries and HTTP validators together. Advancing
  an ETag after a failed write can hide missing articles behind a later 304.
  Keep HTTP, parsing and retry delays outside the write transaction.
- Preserve entry IDs and first-seen times on edits. Callers checkpoint IDs
  externally. Schema changes need a migration for existing databases.

## Working here

Use English Go doc comments, CLI messages and Conventional Commit subjects.
Keep the architecture notes in Chinese.

Run from the repository root with the Go version in `go.mod`. Build with
`go build ./cmd/feedsync`. For sync or storage changes, `go test -race ./...`
on Linux exercises the CLI with temporary SQLite databases, loopback HTTP
and a separate lock-contending process. Use a disposable `--db` for manual
examples to avoid writing to the user's archive.

## Further guidance

- [Architecture and concurrency](docs/design.md)
- [Release preparation and version checks](docs/releasing.md)
