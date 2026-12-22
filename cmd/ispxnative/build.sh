#!/bin/bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
. "$SCRIPT_DIR/../internal/macos_go_toolchain.sh"
configure_macos_go_toolchain >&2

GOOS="$(go env GOOS | tr -d '\r')"
GOARCH="$(go env GOARCH | tr -d '\r')"

case "${GOOS}" in
    darwin)  EXT="dylib" ;;
    linux)   EXT="so" ;;
    windows) EXT="dll" ;;
    *)
        echo "Unsupported OS: ${GOOS}" >&2
        exit 1
        ;;
esac

LDFLAGS=""
if [[ "${GOOS}" == "windows" ]]; then
    LDFLAGS="-extldflags=-Wl,--allow-multiple-definition"
fi

bridge="gdspx-${GOOS}-${GOARCH}.${EXT}"
if [[ "${1:-}" != --name ]]; then
    go build -buildmode c-shared -ldflags "$LDFLAGS" -o "$bridge" >&2
fi
printf '%s\n' "$bridge"
