#!/bin/bash
set -euo pipefail

if (( $# > 1 )) || [[ $# == 1 && ${1:-} != --cached ]]; then
    echo "Usage: $0 [--cached]  (prints the SDK directory)" >&2
    exit 2
fi

reflectx_version=v1.8.3
host_os="$(go env GOHOSTOS)"
host_arch="$(go env GOHOSTARCH)"
export GOOS="$host_os" GOARCH="$host_arch"
cache_dir=
if [[ ${1:-} == --cached ]]; then
    sdk_name="$(go env GOVERSION)-$host_os-$host_arch-$reflectx_version"
    cache_dir="${XDG_CACHE_HOME:-$HOME/.cache}/spx/iface_patch"
    mkdir -p -- "$cache_dir"
    cache_dir="$(cd -- "$cache_dir" && pwd)"
    if [[ -x "$cache_dir/$sdk_name/bin/go" ]]; then
        printf '%s\n' "$cache_dir/$sdk_name"
        exit 0
    fi
fi

source "$(dirname -- "${BASH_SOURCE[0]}")/../internal/macos_go_toolchain.sh"
configure_macos_go_toolchain
stock_goroot="$(go env GOROOT)"
if [[ -n $cache_dir ]]; then
    staging_dir="$(mktemp -d "$cache_dir/.prepare.XXXXXX")"
    patch_goroot="$staging_dir/$sdk_name"
else
    staging_dir="$(mktemp -d "$HOME/go-iface-patch.XXXXXX")"
    patch_goroot="$staging_dir"
fi
trap 'rm -rf -- "$staging_dir"' EXIT
mkdir -p -- "$patch_goroot"

cp -R "$stock_goroot/." "$patch_goroot/"
chmod -R u+w "$patch_goroot"
GOROOT="$stock_goroot" GOTOOLCHAIN=local "$stock_goroot/bin/go" run \
    "github.com/goplus/reflectx/cmd/iface_patch@$reflectx_version" "$patch_goroot" >&2
(cd "$patch_goroot/src" && GOTOOLCHAIN=local GOROOT_BOOTSTRAP="$stock_goroot" bash ./make.bash) >&2

if [[ -n $cache_dir ]]; then
    # Publish a complete tree. Concurrent builders can reuse the first one installed.
    if ! mv -- "$patch_goroot" "$cache_dir/" 2>/dev/null && [[ ! -x "$cache_dir/$sdk_name/bin/go" ]]; then
        echo "Could not install the patched SDK in $cache_dir/$sdk_name" >&2
        exit 1
    fi
    patch_goroot="$cache_dir/$sdk_name"
else
    trap - EXIT
fi
printf '%s\n' "$patch_goroot"
