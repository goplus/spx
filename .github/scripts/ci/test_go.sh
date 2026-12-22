#!/usr/bin/env bash
# Run native Go tests with optional cross-package coverage.
set -euo pipefail

cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../../.."

module_path=github.com/goplus/spx/v4
test_packages=()
# Keep discovery separate so an error cannot silently run a partial package list.
packages="$(go list ./...)"
while IFS= read -r package; do
  # A trailing slash matches both a package tree's root and its children.
  case "$package/" in
    # Exclude examples and generated bindings (covered through pkg/ispx).
    /|\
    "$module_path"/test/*|"$module_path"/tutorial/*|\
    "$module_path"/pkg/ispx/internal/pkg/*) continue ;;
  esac
  test_packages+=("$package")
done <<< "$packages"

if [ "${#test_packages[@]}" -eq 0 ]; then
  echo "No Go packages selected for testing" >&2
  exit 1
fi

if [ "${1:-}" = --cover ]; then
  shift
  # Instrument the same packages selected for testing.
  coverpkg=$(IFS=,; printf '%s' "${test_packages[*]}")
  set -- "-coverpkg=$coverpkg" "$@"
fi
go test "$@" "${test_packages[@]}"
