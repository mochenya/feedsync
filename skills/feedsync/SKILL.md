---
name: feedsync
description: Use feedsync to manage feed subscriptions, sync articles, query the local archive, or install, configure and update the CLI.
---

[feedsync](https://github.com/mochenya/feedsync) syncs RSS, Atom and JSON Feed into local SQLite for offline reading and digests. [CLI reference](https://github.com/mochenya/feedsync/blob/main/docs/cli.md)

## Install on Linux or macOS

```sh
curl -fsSL https://raw.githubusercontent.com/mochenya/feedsync/main/scripts/install.sh | sh
```

The installer writes the latest stable release to `~/.local/bin/feedsync` without editing shell profiles. If needed, run `export PATH="$HOME/.local/bin:$PATH"`. Set `FEEDSYNC_INSTALL_DIR` or `FEEDSYNC_VERSION` (e.g. `v0.1.1`) on the `sh` side of the pipe to override defaults.

## Subscriptions and sync

```sh
feedsync feed list --all --format json
feedsync group list --format json
feedsync group add engineering
feedsync feed add 'https://go.dev/blog/feed.atom' --name go-blog --group engineering --sync --format json
feedsync sync --group engineering --format json
```

- Names are case-sensitive. `--all` includes archived feeds. Adding requires a unique absolute HTTP(S) URL and unique `--name`. Optional `--group` is repeatable and requires existing groups. For an existing feed, use `feedsync group attach GROUP FEED`.
- `--sync` fetches after registration. On fetch failure, retry `feedsync sync --feed NAME`. On sync exit 3, inspect JSON `results[]` for incomplete coverage.
- `sync` and `query` combine repeated `--feed NAME` and `--group NAME` by union. Omit both for all feeds.

## Offline queries

```sh
feedsync query --group engineering --time-field published \
  --since 2026-12-30T00:00:00+08:00 --until 2026-12-31T00:00:00+08:00 \
  --order desc --limit 20 --fields id,feed,effective_at,title,link,summary --plain --max-chars 300 --format json
feedsync show 42 --fields id,title,link,content --plain --max-chars 5000 --format json
```

- Sync first for fresh results. Both time bounds are optional. Use RFC 3339 with seconds and `Z` or `±HH:MM`. `--since` is inclusive and `--until` exclusive. Output is UTC.
- `--time-field` filters and sorts by `published` (publication or first seen), `seen` (first seen), or `changed` (insertions and edits). `--order asc|desc`, `--limit 1..10000`.
- `--fields` accepts a comma-separated subset of `id,feed,external_id,title,link,author,summary,content,categories,published_at,updated_at,first_seen_at,changed_at,effective_at`.
- `--plain` strips markup. `--max-chars` caps each summary and content field (`truncated: true`). `--max-bytes` caps stdout.
- JSON returns `entries[]`. While `meta.has_more`, pass `meta.next_cursor` to `--cursor` with unchanged filters and order. JSONL omits metadata. `show` takes an entry ID and returns one object.
- For incremental reads, `feedsync query --after-id 0 --format json` returns higher IDs ascending. Save the last successfully processed ID per database and selection. Omit time flags and `--order desc`. Edits retain IDs, so track them separately with `--time-field changed`.

## Configuration and updates

| Default paths | `config.toml` directory | `feedsync.db` directory |
| --- | --- | --- |
| Linux (XDG defaults) | `~/.config/feedsync` | `~/.local/share/feedsync` |
| macOS | `~/Library/Application Support/feedsync` | Same as config |
| Windows | `%APPDATA%\feedsync` | `%LOCALAPPDATA%\feedsync` |

- `feedsync config path --format json` resolves `config` and `db`. Override with `--config PATH` and `--db PATH`.
- `feedsync config show` prints effective TOML. `feedsync config init` creates the optional file without overwriting.
- `feedsync version` prints the installed version. `feedsync update --check --format json` checks GitHub Releases. Run `feedsync update` only when asked to upgrade the CLI.
