#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail
output="${1:?usage: build.sh OUTPUT [go build flags]}"
shift
[[ "$output" = /* ]] || output="$PWD/$output"
cd "$(dirname "$0")"
export GOWORK=off

if [[ "$(go env GOOS)" == darwin && "$(go env GOARCH)" == amd64 ]]; then
    # A native C host has no Go symbols when Delve first chooses the TLS slot.
    # Patch only this build's vendored copy of the pinned dependency.
    work="$(cd "${TMPDIR:-/tmp}" && mktemp -d "$PWD/spx-delve.XXXXXXXX")"
    trap 'rm -rf "$work"' EXIT
    cp ./*.go go.mod go.sum "$work/"
    go -C "$work" mod vendor
    patch -f -F 0 -p1 -d "$work/vendor/github.com/go-delve/delve" < delve-darwin-amd64.patch
    cd "$work"
    set -- "$@" -mod=vendor
fi

go build -trimpath "$@" -o "$output" .
