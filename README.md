<div align="center">

# feedsync

**Sync RSS, Atom and JSON Feed into SQLite. Query the archive offline.**

[![CI](https://github.com/mochenya/feedsync/actions/workflows/ci.yml/badge.svg)](https://github.com/mochenya/feedsync/actions/workflows/ci.yml)
[![Latest release](https://img.shields.io/github/v/release/mochenya/feedsync?color=0e7490)](https://github.com/mochenya/feedsync/releases/latest)
[![Go](https://img.shields.io/badge/Go-1.27.5-007d9c?logo=go&logoColor=white)](go.mod)
[![License](https://img.shields.io/badge/license-MIT-27864b)](LICENSE)

[Install](#install) · [Agent skill](#agent-skill) · [Quick start](#quick-start) · [CLI reference](docs/cli.md) · [Design 中文](docs/design.md)

</div>

```console
$ feedsync sync --group engineering
FEED       STATUS     NEW  UPDATED  TIME   DETAIL
go-blog    synced     3    1        342ms  content_changed
rust-blog  unchanged  0    0        215ms  not_modified

2 feeds, 3 new, 1 updated, 0 failed, 0 deferred, 0 busy, 0 cancelled in 352ms
```

Run feedsync from your terminal, a scheduled job, or an agent. Each invocation
exits when the work is done. Only sync operations contact publishers.

- **Keep a personal archive.** Articles stay searchable by time and source
  after they disappear from the publisher's feed.
- **Fetch only what changed.** Conditional requests save bandwidth. Body and
  article hashes skip duplicate work even on feeds without ETags.
- **Share one database.** Overlapping commands coordinate with per-feed locks.
  Query committed entries while another process syncs.
- **Control what an agent reads.** Select fields, cap text and total output,
  and continue with a cursor or an entry ID.

## Install

### Linux and macOS

```sh
curl -fsSL https://raw.githubusercontent.com/mochenya/feedsync/main/scripts/install.sh | sh
export PATH="$HOME/.local/bin:$PATH"
feedsync version
```

The [installer](scripts/install.sh) verifies the latest stable release against
`checksums.txt` and replaces `~/.local/bin/feedsync`. It supports amd64 and arm64
and requires `curl`, `tar` and either `sha256sum` or `shasum`. The PATH change
applies to the current shell only.

To pin a version or change the install directory, download the script and run it locally.

```sh
FEEDSYNC_VERSION=v0.1.1 FEEDSYNC_INSTALL_DIR="$HOME/bin" sh install.sh
```

### Agent skill

Install the [feedsync skill](skills/feedsync/SKILL.md) for your coding agent
from your project directory.

```sh
npx skills add mochenya/feedsync --skill feedsync
```

The skill covers subscriptions, sync and offline queries. Install the CLI
separately and make sure `feedsync` is on the agent's PATH.

### Update

```sh
feedsync update --check
feedsync update
```

On Linux, macOS and Windows, the second command replaces the running
executable when a newer stable release exists. For package-managed installations, use your
package manager instead. Older binaries without this command can be upgraded
by running the installer again.

### Manual installation

Download the archive for your system from the [latest release](https://github.com/mochenya/feedsync/releases/latest).
Compare its SHA-256 digest with `checksums.txt`, extract the archive and put
`feedsync` or `feedsync.exe` on your PATH.

| System | Intel / AMD 64-bit | ARM 64-bit |
| --- | --- | --- |
| Linux | `linux_amd64.tar.gz` | `linux_arm64.tar.gz` |
| macOS | `darwin_amd64.tar.gz` | `darwin_arm64.tar.gz` (Apple silicon) |
| Windows | `windows_amd64.zip` | `windows_arm64.zip` |

With Go 1.27.5 or later, install directly from the module.

```sh
go install github.com/mochenya/feedsync/cmd/feedsync@latest
feedsync version
```

## Quick start

```sh
feedsync group add engineering --note "Languages and infrastructure"
feedsync feed add https://go.dev/blog/feed.atom --name go-blog --group engineering
feedsync sync --group engineering
feedsync query --group engineering --limit 10
```

Pick an entry ID from the table and run `feedsync show ID --plain`. The archive
contains what the publisher includes in the feed. A summary-only feed yields
a summary. No separate page scraping is involved.

### Build a digest

Select a publication window with inclusive start and exclusive end. A missing
publication date falls back to the time feedsync first saw the article.

```sh
feedsync query --group engineering \
  --since 2026-12-01T00:00:00Z --until 2027-01-01T00:00:00Z \
  --fields id,title,link --format jsonl
```

### Give an agent a bounded page

```sh
feedsync query --group engineering --after-id 0 \
  --fields id,title,link,summary --plain \
  --max-chars 300 --max-bytes 65536 --format json
```

Entries arrive in ascending ID order, including articles published earlier
but collected late. Save the last successfully processed ID in your caller.
Pass it to `--after-id` next time. For edits, use `--time-field changed`.

### Move subscriptions between machines

```sh
feedsync export > subscriptions.toml
feedsync --db another.db import subscriptions.toml
```

The TOML export includes groups, notes and active or paused subscriptions.
History and sync state stay local. Treat private feed URLs as sensitive.

## Local files

Run `feedsync config path` for resolved locations. Configuration is optional.
Use `feedsync config init` to create a TOML file and `feedsync config show` to
inspect settings. Override paths with `--config` and `--db`.

| Platform | Configuration | Database |
| --- | --- | --- |
| Linux | `$XDG_CONFIG_HOME/feedsync/config.toml` | `$XDG_DATA_HOME/feedsync/feedsync.db` |
| macOS | `~/Library/Application Support/feedsync/config.toml` | `~/Library/Application Support/feedsync/feedsync.db` |
| Windows | `%APPDATA%\feedsync\config.toml` | `%LOCALAPPDATA%\feedsync\feedsync.db` |

On Linux, unset or relative XDG paths fall back to `~/.config` and
`~/.local/share`. Keep the database and its locks on a local filesystem.

## Development

From a checkout, run the following commands. Integration tests use temporary
databases and loopback HTTP servers.

```sh
go build ./cmd/feedsync
go vet ./...
go test -race ./...
```

See the [CLI contract](docs/cli.md), [architecture notes](docs/design.md),
[release guide](docs/releasing.md) and [changelog](CHANGELOG.md).

## License

[MIT](LICENSE) © 2026 MoChen
