# Publishing feedsync

## Prepare a release

Choose a stable version such as `0.1.0`. Update the CLI version in
`internal/cli/root.go`, the version headings in the CLI and design docs,
and the dated section under `[Unreleased]` in [the changelog](../CHANGELOG.md).
The release helper extracts that section for GitHub.

From a clean checkout on Linux, preview the exact release layout with Go,
Bash, tar, zip, unzip and sha256sum available.

```sh
scripts/package.sh v0.1.0
(cd dist && sha256sum -c checksums.txt)
```

Use the intended tag in place of the example. The script checks the compiled
version, requires a new `dist/` directory and never pushes or publishes.
Move an existing output directory aside before a new preview.

## Publish

After CI passes on the intended commit and the maintainer approves publication,
create an annotated tag and push that tag explicitly. Use a new version for each
release. For example, the initial release uses these commands.

```sh
git tag -a v0.1.0 -m "Release v0.1.0"
git push origin refs/tags/v0.1.0
```

The [release workflow](../.github/workflows/release.yml) runs the
[CI checks](../.github/workflows/ci.yml) on the tag before packaging. Only
the publishing job can write repository contents. It uses the built-in
GitHub token to publish the existing tag with six archives and a SHA-256
manifest. Linux and macOS use tar.gz, Windows uses zip. Each target has
amd64 and arm64 builds with CGO disabled.

Check the [release page](https://github.com/mochenya/feedsync/releases) for
the expected tag, notes and assets. Verify downloads against the manifest.
If an upload fails, inspect any draft and attached assets before retrying.
Avoid moving published tags. Ship corrections in a new version.
