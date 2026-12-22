#!/usr/bin/env bash
set -euo pipefail

source "$(dirname -- "${BASH_SOURCE[0]}")/platform.sh"
: "${BUILDCTL:?}" "${GITHUB_OUTPUT:?}"
export GOWORK=off
setup_args=(host)
if [ -n "${ENGINE_ASSET_DIR:-}" ]; then
  setup_args+=(--asset-dir "$ENGINE_ASSET_DIR")
else
  setup_args+=(--published-runtime)
fi
"$BUILDCTL" setup "${setup_args[@]}"
bin_dir="$("$BUILDCTL" env bin-dir | tr -d '\r')"
spx_bin="$(normalize_path "$bin_dir")/spx$(go env GOEXE | tr -d '\r')"
test -f "$spx_bin"
printf 'spx-bin=%s\n' "$spx_bin" >> "$GITHUB_OUTPUT"
