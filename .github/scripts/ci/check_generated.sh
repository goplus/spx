#!/usr/bin/env bash
# Generate and check committed bindings before tests create unrelated outputs.
set -euo pipefail

if [ "$#" -ne 0 ]; then
  echo "usage: $0" >&2
  exit 2
fi

cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../../.."

# Generation rewrites embedded types. Preserve local and staged edits.
dirty=$(git status --porcelain --untracked-files=all -- ':(glob)pkg/ispx/internal/pkg/**/export.types')
if [ -n "$dirty" ]; then
  printf 'Commit or stash type snapshot changes before generation:\n%s\n' "$dirty" >&2
  exit 1
fi

SPX_MODULE_SRC="$PWD/godot_modules/spx" go -C internal/cmd/codegen run .
go generate ./pkg/ispx

git diff --exit-code

# Include untracked outputs: git diff alone misses newly generated files.
# Keep these roots aligned with codegen and the runtime go:generate commands.
untracked=$(git ls-files --others --exclude-standard -- \
  internal/gdengine internal/engine/wrap pkg/spx/pkg/engine \
  godot_modules/spx \
  pkg/ispx/internal/pkg pkg/ispx/private_interface_methods_gen.go)
if [ -n "$untracked" ]; then
  printf 'Generated files are not tracked:\n%s\n' "$untracked" >&2
  exit 1
fi
