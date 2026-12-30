# Changelog

## [Unreleased]

## [0.1.1] - 2026-12-30

### Added

- Install stable GitHub releases on Linux and macOS with `scripts/install.sh`.
- Check for updates with `feedsync update --check` and upgrade in place with
  `feedsync update` on Linux, macOS and Windows.
- Install the feedsync agent skill with `npx skills add mochenya/feedsync --skill feedsync`.

## [0.1.0] - 2026-12-30

### Added

- Manage local subscriptions, notes, groups and portable TOML exports.
- Synchronize RSS, Atom and JSON Feed sources with conditional requests,
  content deduplication, per-feed locks and retry policies.
- Query the archive by publication, observation or change time, or consume
  new entries in ascending ID order.
- Select fields, paginate and restrict output size in table, JSON and JSON Lines formats.
- Resolve platform-specific paths on Linux, macOS and Windows.
