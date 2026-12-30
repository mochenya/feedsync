#!/usr/bin/env bash
# Build a local release candidate without pushing a tag or contacting GitHub.
set -euo pipefail
cd "$(dirname "$0")/.."

tag=${1:-}
if [[ ! $tag =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "Usage: scripts/package.sh vMAJOR.MINOR.PATCH" >&2
  exit 2
fi
version=${tag#v}
export CGO_ENABLED=0
actual=$(go run -mod=readonly ./cmd/feedsync version)
if [[ $actual != "feedsync $version" ]]; then
  echo "Tag $tag disagrees with the CLI version ($actual)." >&2
  exit 1
fi

# Keep unrelated or stale files out of the upload globs.
mkdir dist
awk -v header="[$version]" '
  /^## / { if (found) exit; found = ($2 == header); next }
  found {print}
' CHANGELOG.md > dist/notes.md
if ! grep -q '[^[:space:]]' dist/notes.md; then
  echo "Missing release notes for $version in CHANGELOG.md." >&2
  exit 1
fi

for os in linux darwin windows; do
  for arch in amd64 arm64; do
    base="feedsync_${version}_${os}_${arch}"
    exe=feedsync
    if [[ $os == windows ]]; then exe=feedsync.exe; fi
    echo "Building $os/$arch"
    mkdir "dist/$base"
    GOOS=$os GOARCH=$arch go build -mod=readonly -trimpath -ldflags="-s -w" \
      -o "dist/$base/$exe" ./cmd/feedsync
    cp README.md LICENSE CHANGELOG.md "dist/$base/"
    cp -R docs "dist/$base/"
    if [[ $os == windows ]]; then
      (cd dist && zip -qr "$base.zip" "$base" && unzip -tq "$base.zip")
    else
      tar -C dist -czf "dist/$base.tar.gz" "$base"
      tar -tzf "dist/$base.tar.gz" >/dev/null
    fi
  done
done
(cd dist && sha256sum ./*.tar.gz ./*.zip > checksums.txt && sha256sum -c checksums.txt)
