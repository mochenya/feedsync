# feedsync CLI reference · 0.1.0

## Invocation

```text
feedsync [global flags] COMMAND [arguments] [flags]
```

Use `feedsync help COMMAND`, `feedsync COMMAND --help`, or `feedsync version`.
The same binary also accepts `-h` and `-v`. Names are case sensitive. Quote
spaces in names and notes. Names must be nonempty, have no leading or trailing
whitespace or control characters, and cannot start with a dash.

| Global flag | Meaning |
| --- | --- |
| `--config PATH` | TOML settings file. Overrides `FEEDSYNC_CONFIG`. |
| `--db PATH` | Local database file. Overrides `FEEDSYNC_DB`. |
| `--format table\|json\|jsonl` | Output encoding. Defaults to table. |
| `-q`, `--quiet` | Suppress table-mode confirmations, sync reports and non-JSON cursor hints. |

Path precedence is flag, environment, then [platform default](../README.md#local-files).
Other options use explicit flags, TOML, then built-in defaults.
Explicitly selected configuration files must exist except for `config init` and
`config path`. The first database command initializes the database if missing.
Only `sync` and `feed add --sync` fetch remote feeds.

## Update feedsync

```sh
feedsync update --check --format json
feedsync update
```

Only an explicit `update` command contacts GitHub Releases. It ignores
`--config` and `--db`, defaults to table output and never opens SQLite.
`--check` only resolves the latest stable tag. Without it, a newer release
is installed on Linux, macOS and Windows (amd64/arm64) by replacing the
resolved executable in its directory. That directory must be writable.
No privileges are requested.

On Windows, the updater moves the running executable to
`.feedsync-update-*/previous.exe` beside the installation before moving the
new executable into place. If installation fails, it attempts to restore
the original. If interrupted between moves, restore `previous.exe` to the
original path when that path is missing. A successful update may leave a
locked `retired.exe` for cleanup on the next upgrade.

JSON and JSONL return one object. For example, checking for a newer release
could print `{"current":"0.1.0","latest":"0.2.0","status":"available"}`.
`current` is the version at startup. Status is `available` for a pending
upgrade, `updated` after replacement, or `up_to_date` when the installed
version is equal or newer. All three exit 0. Use the status field in scripts.
`--quiet` suppresses table output. Discovery, download, checksum and install
failures exit 1. Invalid flags or arguments exit 2.


## Subscriptions

```sh
feedsync group add ai --note "Model releases and research"
feedsync group add engineering
feedsync group update engineering --note "Backend engineering"
feedsync group list --format json
feedsync group show ai

feedsync feed add https://go.dev/blog/feed.atom --name go-blog --group engineering --note "Go team"
feedsync feed list --all
feedsync feed show go-blog --format json
feedsync feed update go-blog --note "Official Go blog"
feedsync group attach ai go-blog
feedsync group detach ai go-blog
feedsync feed disable go-blog
feedsync feed enable go-blog
```

- `feed add URL --name NAME [--group GROUP]... [--note TEXT] [--sync]`
  requires a unique absolute HTTP(S) URL and a unique name. Groups must exist.
  Registration commits before the optional sync. A failed download leaves the
  subscription available for retry.
- `feed update NAME` accepts `--name`, `--note` and `--url`. Use `--note ""`
  to clear the note. A URL change resets remote metadata and validators but
  preserves article identity. Register a new feed for an unrelated source.
- `feed disable NAME` pauses sync. `feed enable NAME` resumes it.
- `feed remove NAME` archives a feed and retains its name, URL, entries and groups.
  `feed restore NAME` reverses the archive while preserving the enabled setting.
  `feed list --all` includes archived subscriptions.
- **Permanent deletion** requires `feed remove NAME --purge --yes`. It deletes
  the subscription, state, memberships and all its entries without a prompt.
- `group remove GROUP` removes the group and its memberships. Feeds survive.
  Group counts and `group show GROUP` list non-archived members, including paused feeds.

JSON lists use `{"feeds":[...]}` or `{"groups":[...]}`. Group records include
`id`, `name`, `note`, and `feed_count`. Group detail includes `group` and a
`feeds` array of names. Feed detail includes `groups`, `enabled`, `archived`,
publisher metadata and `state` with timestamps, failure count and HTTP status.
A missing HTTP status in stored state is represented by zero.
Mutation confirmations use `{"message":"..."}`. Use exit codes for control flow.

## Synchronization

```sh
feedsync sync
feedsync sync --feed go-blog
feedsync sync --group ai --group engineering --wait 30s --timeout 90s --format json
feedsync sync --feed go-blog --force --concurrency 4
feedsync sync --feed go-blog --refresh
feedsync status --format json
```

Both `sync` and `query` accept repeated `--feed NAME` and `--group NAME`.
Selections are combined by union and deduplicated by feed ID. Unknown selectors
fail before fetching. Sync excludes archived feeds and reports disabled ones
as skipped. Query includes their retained history, even with group filters.

| Flag | Behavior |
| --- | --- |
| `--force` | Ignore the five-minute freshness interval and local failure backoff. Keep HTTP validators. |
| `--refresh` | Also bypass validators and body hash checks. Entry identity still applies. |
| `--wait 10s` | Maximum lock wait per feed. Use `0s` for immediate busy results. |
| `--timeout 0s` | Batch deadline after selection. Zero disables the additional deadline. |
| `--concurrency 8` | Process-local HTTP request ceiling. The per-host limit still applies. |

Neither override bypasses a lock, a concurrent result, or a recorded server
cooldown. One failing feed does not roll back other commits.
`status` returns `feeds`, `archived`, `failed`, `groups`, and `entries` counts.

A JSON report includes `started_at`, `finished_at`, `duration_ms`, `summary`
and `results`. Summary counts each status plus `total`, `new_entries` and
`updated_entries`. Each result has `feed`, `status`, `new`, `updated`, `attempts`,
and `duration_ms`. Optional `reason`, `http_status`, `error`, and `retry_at`
provide diagnostics. Results follow subscription ID order.

| Status | Meaning |
| --- | --- |
| `synced` | Articles were inserted or changed. |
| `unchanged` | HTTP 304, identical body, or no article changes. |
| `skipped` | Fresh or disabled. |
| `reused` | A concurrent process committed success. Local change counts are zero. |
| `deferred` | Rate limit or persistent failure backoff. Check `retry_at`. |
| `busy` | Lock wait expired. |
| `failed` | Request, parsing, lock, timeout or storage error. |
| `cancelled` | Batch interrupted or its deadline expired. |

A waiting process also reuses committed failures. Inspect the status as well
as the reason. A request may retry after temporary network errors or HTTP
408, 429, 500, 502, 503 or 504. Long server delays are recorded rather than
slept through. Local backoff starts at one minute and doubles up to one hour.

## Query and show

```sh
feedsync query --group engineering --since 2026-12-29T00:00:00+08:00 --until 2026-12-30T00:00:00+08:00
feedsync query --time-field seen --order asc --limit 10 --format json
feedsync query --after-id 0 --fields id,feed,title,link,summary --plain --max-chars 300 --max-bytes 65536 --format json
feedsync show 1 --fields id,title,content --plain --format json
```

| Option | Contract |
| --- | --- |
| `--time-field published` | Filter and sort on `effective_at`, the publication time with first-seen fallback. |
| `--time-field seen` | Use local `first_seen_at`. |
| `--time-field changed` | Use local `changed_at`, including first insertion. |
| `--since`, `--until` | RFC 3339 with explicit offset or Z. Inclusive start, exclusive end. Either may be omitted. |
| `--order asc\|desc` | Default descending. Ties use ID in the same direction. |
| `--after-id N` | IDs strictly greater than N, ascending. Cannot combine with time filters or descending order. |
| `--limit N` | 1–10000 entries per page, default 20. |
| `--cursor TOKEN` | Continue with the same filters and ordering, including the original `--after-id` if used. |
| `--fields LIST` | Comma-separated output fields. |
| `--plain` | Extract text from markup in content and summary before truncating. |
| `--max-chars N` | Per summary and content field in Unicode code points. Query defaults to 500, show defaults to unlimited. Zero disables. |
| `--max-bytes N` | Total stdout budget including metadata and final newline. Zero disables. |

`show ID` accepts the last four options and returns one object in JSON.
The selectable fields are `id`, `feed`, `external_id`, `title`, `link`, `author`,
`summary`, `content`, `categories`, `published_at`, `updated_at`, `first_seen_at`,
`changed_at` and `effective_at`. Missing remote dates are null. Other missing
text fields are empty strings and categories are an array. Timestamps use UTC
with millisecond storage precision. HTML may be present unless `--plain` is used.

Query table defaults to ID, feed, effective time, title and link. JSON and JSONL
also include publication time, first observation and summary. Truncated objects
include `"truncated":true`. Without truncation the marker is absent.

An empty JSON page is a successful result.

```json
{"entries":[],"meta":{"count":0,"has_more":false,"next_cursor":null}}
```

JSON pagination ends when `has_more` is false. A byte limit stops before a
partial record. If even one record plus required metadata cannot fit, the
command exits 2 without writing a partial document. Table and JSONL modes
print a continuation hint on stderr unless quiet. JSONL emits one complete
record per line for list, sync and query operations, without batch metadata.

### Agent checkpoint recipe

1. Run `feedsync sync --group engineering --format json`. Inspect incomplete results.
2. Run `feedsync query --group engineering --after-id 0 --fields id,title,link --format json`.
3. Process entries in order. Persist the last successfully processed ID in the caller.
4. Repeat with that ID until the page is empty. Retry failed work before advancing.

Keep separate checkpoints per database and selection. Changing group membership
can expose older IDs below an existing checkpoint. Start a fresh scan for
backfill. Edits keep their original ID. Use `--time-field changed` to find edits.
Pages read the live database and do not share a frozen snapshot.

## Configuration and exchange

```sh
feedsync config path
feedsync config init
feedsync config show
feedsync export > subscriptions.toml
feedsync --db another.db import subscriptions.toml
```

`config init` refuses to overwrite an existing file. `config show` prints the
merged TOML settings. Both `config show` and `export` always emit TOML. Version
and help always produce text. Unknown TOML keys are rejected.

```toml
[sync]
concurrency = 8
per_host_concurrency = 2
min_interval = "5m"
lock_timeout = "10s"
feed_timeout = "45s"
command_timeout = "0s"

[sync.backoff]
initial_delay = "1m"
max_delay = "1h"

[http]
timeout = "15s"
max_response_bytes = 10485760
user_agent = "feedsync"

[http.retry]
max_attempts = 3
base_delay = "1s"
max_delay = "8s"
max_wait = "5s"

[storage]
busy_timeout = "5s"

[query]
time_field = "published"
order = "desc"
limit = 20

[output]
format = "table"
max_chars = 500
```

Subscription exports contain non-archived feeds and all groups. Protect files
containing private URLs. Import adds records in one transaction. Duplicate
names, duplicate URLs or missing groups abort the entire import. Include
`enabled = true` for each feed you want to synchronize. Omission means disabled.

```toml
version = 1

[[groups]]
name = "engineering"
note = "Backend engineering"

[[feeds]]
name = "go-blog"
url = "https://go.dev/blog/feed.atom"
note = "Official Go blog"
enabled = true
groups = ["engineering"]
```

## Exit codes

| Code | Meaning |
| --- | --- |
| 0 | Success, including empty results and fresh skips. |
| 1 | Runtime failure or a batch consisting entirely of failures and cancellations. |
| 2 | Invalid command, flag, settings, query or sync selector. |
| 3 | Partial sync or any outstanding busy or deferred work. |

Command errors go to stderr. A sync report remains on stdout even on exit 1
or 3 when the batch ran. Parse result fields instead of human-readable messages.
