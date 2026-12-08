#!/bin/bash
set -euo pipefail

usage() {
    echo "Usage: $0"
}

if [ "$#" -eq 1 ]; then
    case "$1" in
        -h|--help) usage; exit 0 ;;
    esac
fi
if [ "$#" -gt 0 ]; then
    usage >&2
    exit 2
fi

script_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
cd -- "$script_dir"

GOOS=js GOARCH=wasm go build -trimpath -ldflags "-s -w" -o "$script_dir/ispx.wasm" .
