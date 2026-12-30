# Publishing feedsync with GoReleaser

## Prepare

Choose a new stable version. Update the CLI version in `internal/cli/root.go`,
the headings in the CLI and design docs, and the dated section under
`[Unreleased]` in [the changelog](../CHANGELOG.md). Keep the heading in the
form `## [MAJOR.MINOR.PATCH] - YYYY-MM-DD`. The workflow checks the CLI version
against the tag and extracts this section for the release notes.

## Preview locally

Use the Go toolchain from `go.mod` and [GoReleaser](https://goreleaser.com/install/)
v2.20.7, matching the pinned GitHub Actions version. Run from the repository
root. Move any previous output you need out of `dist/` first. The `--clean`
flag removes that directory before building.

```sh
goreleaser check
goreleaser release --snapshot --clean
(cd dist && sha256sum -c checksums.txt)
```

Snapshots use development version names and skip publishing. On macOS,
use `shasum -a 256 -c checksums.txt` inside `dist/`. To rehearse a tagged
release in a clean checkout, use `goreleaser release --skip=publish --clean`
instead of the snapshot command.

## Publish

Once CI passes and the maintainer approves publication, create an annotated
tag on the intended commit. These commands derive the tag from the CLI.
Confirm the printed version is the new one before creating it.

```sh
go run ./cmd/feedsync version
version=$(go run ./cmd/feedsync version | cut -d' ' -f2)
git tag -a "v$version" -m "Release v$version"
git push origin "refs/tags/v$version"
```

The [release workflow](../.github/workflows/release.yml) first runs the
[CI checks](../.github/workflows/ci.yml) on the tag. Only the publishing job
has write access. It checks out full history and passes the release notes
and GitHub token to GoReleaser.

[The GoReleaser configuration](../.goreleaser.yaml) defines the six archives
and their SHA-256 manifest. Linux and macOS use tar.gz, Windows uses zip.
Each system has amd64 and arm64 builds with CGO disabled. Archives include
the executable, license, README, changelog and documentation.

Check the [release page](https://github.com/mochenya/feedsync/releases) for
the intended tag, notes and seven uploaded assets. Verify downloads against
the manifest. Inspect existing assets before retrying a failed upload.
Keep published tags in place and ship corrections in a new version.

Both `scripts/install.sh` and `internal/update` depend on the stable
`vMAJOR.MINOR.PATCH` tag, archive names, wrapper directory and checksum
manifest. After publishing, verify discovery and installation in a temporary
directory from the repository root.

```sh
(
  set -eu
  dir=$(mktemp -d)
  trap 'rm -rf "$dir"' EXIT
  FEEDSYNC_INSTALL_DIR="$dir" sh scripts/install.sh
  "$dir/feedsync" version
  "$dir/feedsync" update --check --format json
)
```
