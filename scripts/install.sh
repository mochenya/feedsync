#!/bin/sh
set -eu

fail() {
    printf 'Error: %s\n' "$*" >&2
    exit 1
}

download() {
    curl -fsSL --proto '=https' --proto-redir '=https' --connect-timeout 10 --max-time 120 "$@"
}

main() {
    base=https://github.com/mochenya/feedsync/releases
    dir=${FEEDSYNC_INSTALL_DIR:-"$HOME/.local/bin"}
    case "$dir" in /*) ;; *) dir="$PWD/$dir" ;; esac
    case $(uname -s) in
        Linux) os=linux ;;
        Darwin) os=darwin ;;
        *) fail 'Only Linux and macOS are supported' ;;
    esac
    case $(uname -m) in
        x86_64|amd64) arch=amd64 ;;
        arm64|aarch64) arch=arm64 ;;
        *) fail 'Only amd64 and arm64 are supported' ;;
    esac
    tag=${FEEDSYNC_VERSION:-}
    if [ -z "$tag" ]; then
        url=$(download -I -o /dev/null -w '%{url_effective}' "$base/latest")
        tag=${url#"$base/tag/"}
    fi
    case "$tag" in *[!v0-9.]*) fail 'No valid stable release tag found' ;; esac
    printf '%s\n' "$tag" | grep -Eq '^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$' ||
        fail 'Expected a release tag like v1.2.3'

    mkdir -p "$dir"
    target=$dir/feedsync
    if [ -L "$target" ] || { [ -e "$target" ] && [ ! -f "$target" ]; }; then
        fail "Refusing to replace $target"
    fi
    tmp=$(mktemp -d "$dir/.feedsync-install.XXXXXXXX")
    trap 'rm -rf "$tmp"' EXIT
    trap 'exit 1' HUP INT TERM
    name=feedsync_${tag#v}_${os}_${arch}
    archive=$name.tar.gz
    download -o "$tmp/checksums.txt" "$base/download/$tag/checksums.txt"
    expected=$(awk -v file="$archive" 'NF == 2 && ($2 == file || $2 == "./" file) {print $1}' "$tmp/checksums.txt")
    [ -n "$expected" ] || fail "Missing checksum for $archive"
    download -o "$tmp/$archive" "$base/download/$tag/$archive"
    if command -v sha256sum >/dev/null 2>&1; then
        actual=$(sha256sum < "$tmp/$archive")
    else
        actual=$(shasum -a 256 < "$tmp/$archive")
    fi
    [ "${actual%% *}" = "$expected" ] || fail "SHA-256 mismatch for $archive"
    tar -xzOf "$tmp/$archive" "$name/feedsync" > "$tmp/feedsync"
    [ -s "$tmp/feedsync" ] || fail 'Missing executable'
    chmod 755 "$tmp/feedsync"
    mv -f "$tmp/feedsync" "$target"
    printf 'Installed feedsync %s at %s\n' "$tag" "$target"
    if [ "$(command -v feedsync || true)" != "$target" ]; then
        printf 'Put %s first on your PATH to use this installation.\n' "$dir" >&2
    fi
}

main "$@"
