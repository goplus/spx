#!/bin/bash
set -euo pipefail

usage() {
    echo "Usage: $0 [--base|--ai]"
    echo "Build ispx.wasm; SPX_ISPX_PROFILE selects base or ai (default: ai)."
    echo "PATCHED=1 prepares and reuses a patched Go SDK; PATCHED=0 selects stock Go."
    echo "SPX_PATCH_GOROOT selects a rebuilt iface_patch Go SDK of the same version."
}

profile="${SPX_ISPX_PROFILE:-ai}"
if [ "$#" -gt 1 ]; then
    usage >&2
    exit 2
fi
if [ "$#" -eq 1 ]; then
    case "$1" in
        --base|--ai) profile="${1#--}" ;;
        -h|--help) usage; exit 0 ;;
        *) usage >&2; exit 2 ;;
    esac
fi

script_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
case "$profile" in
    base) module_dir="$script_dir" ;;
    ai) module_dir="$script_dir/ai" ;;
    *) echo "Invalid SPX_ISPX_PROFILE: $profile (expected base or ai)" >&2; exit 2 ;;
esac

case "${PATCHED:-}" in
    '') ;;
    0) unset SPX_PATCH_GOROOT ;;
    1)
        if [[ -z ${SPX_PATCH_GOROOT:-} ]]; then
            SPX_PATCH_GOROOT="$(cd -- "$module_dir" && bash "$script_dir/prepare-patched-go.sh" --cached)"
        fi
        ;;
    *) echo "Invalid PATCHED: $PATCHED (expected 0 or 1)" >&2; exit 2 ;;
esac

go_cmd=go
build_flags=(-trimpath -ldflags "-s -w")
if [[ -n ${SPX_PATCH_GOROOT:-} ]]; then
    stock_version="$(go -C "$module_dir" env GOVERSION)"
    GOROOT="$(cd -- "$SPX_PATCH_GOROOT" && pwd)"
    export GOROOT GOTOOLCHAIN=local
    go_cmd="$GOROOT/bin/go"
    patch_version="$("$go_cmd" env GOVERSION)"
    if [[ $patch_version != "$stock_version" ]]; then
        echo "SPX_PATCH_GOROOT uses $patch_version and must match $stock_version for wasm_exec.js" >&2
        exit 1
    fi
    case "$("$go_cmd" env GOFLAGS)" in
        *-tags*) echo "Patch mode sets -tags; remove -tags from GOFLAGS" >&2; exit 1 ;;
    esac
    for tool in compile asm; do
        if ! "$go_cmd" tool "$tool" -ifacefuncval -V >/dev/null 2>&1; then
            echo "SPX_PATCH_GOROOT requires a fully rebuilt iface_patch SDK ($tool lacks -ifacefuncval)" >&2
            exit 1
        fi
    done
    build_flags+=(-tags=goplus.ifacefuncval)
    echo "Building ispx.wasm with patched $patch_version ($GOROOT)" >&2
fi

GOOS=js GOARCH=wasm "$go_cmd" -C "$module_dir" build "${build_flags[@]}" -o "$script_dir/ispx.wasm" .
