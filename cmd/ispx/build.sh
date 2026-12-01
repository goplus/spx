#!/bin/bash
set -euo pipefail

usage() {
    echo "Usage: $0 [--base|--ai]"
    echo "Build ispx.wasm; SPX_ISPX_PROFILE selects base or ai (default: ai)."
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

patch_root="${SPX_PATCH_GOROOT:-}"
if [ -n "$patch_root" ]; then
    patch_root="$(cd -- "$patch_root" && pwd)"
fi
cd -- "$module_dir"

go_command=(go)
build_flags=(-trimpath -ldflags "-s -w")
if [ -n "$patch_root" ]; then
    go_command=(env GOROOT="$patch_root" GOTOOLCHAIN=local "$patch_root/bin/go")
    if [ "$(go env GOVERSION)" != "$("${go_command[@]}" env GOVERSION)" ]; then
        echo "SPX_PATCH_GOROOT must match the default Go version for wasm_exec.js compatibility" >&2
        exit 1
    fi
    case "$(go env GOFLAGS)" in
        *-tags*) echo "Patch mode sets -tags; remove -tags from GOFLAGS" >&2; exit 1 ;;
    esac
    for tool in compile asm; do
        if ! "${go_command[@]}" tool "$tool" -ifacefuncval -V >/dev/null 2>&1; then
            echo "SPX_PATCH_GOROOT requires a fully rebuilt iface_patch SDK ($tool lacks -ifacefuncval)" >&2
            exit 1
        fi
    done
    build_flags+=(-tags=goplus.ifacefuncval)
fi

GOOS=js GOARCH=wasm "${go_command[@]}" build "${build_flags[@]}" -o "$script_dir/ispx.wasm" .
