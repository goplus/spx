#!/bin/bash
set -e

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
. "$SCRIPT_DIR/../internal/macos_go_toolchain.sh"
configure_macos_go_toolchain

GOOS="$(go env GOOS)"
GOARCH="$(go env GOARCH)"

case "${GOOS}" in
    darwin)  EXT="dylib" ;;
    linux)   EXT="so" ;;
    windows) EXT="dll" ;;
    *)
        echo "Unsupported OS: ${GOOS}" >&2
        exit 1
        ;;
esac

linker_flags=()
if [[ "${GOOS}" == "windows" ]]; then
    linker_flags+=("-extldflags=-Wl,--allow-multiple-definition")
fi

build_flags=()
if [[ "${SPX_GO_DEBUG:-0}" == "1" ]]; then
    # Darwin defaults to omitting DWARF for c-shared libraries.
    linker_flags+=("-w=false" "-compressdwarf=false")
    build_flags+=("-gcflags=github.com/goplus/spx/v4/...=-N -l" "-gcflags=github.com/goplus/ixgo/...=-N -l")
fi

go build -buildmode c-shared "${build_flags[@]}" -ldflags "${linker_flags[*]}" -o "gdspx-${GOOS}-${GOARCH}.${EXT}"
