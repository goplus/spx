#!/usr/bin/env bash

log_section() {
  printf '\n== %s ==\n' "$1"
}

log_info() {
  printf '[info] %s\n' "$1"
}

log_success() {
  printf '[ok] %s\n' "$1"
}

log_warn() {
  printf '[warn] %s\n' "$1"
}

log_error() {
  printf '[error] %s\n' "$1" >&2
}

normalize_platform() {
  case "$1" in
    darwin) printf 'macos\n' ;;
    *) printf '%s\n' "$1" | tr '[:upper:]' '[:lower:]' ;;
  esac
}

normalize_arch() {
  case "$1" in
    X64|x64|amd64|x86_64) printf 'x64\n' ;;
    X86|x86|386|i386|i686) printf 'x86\n' ;;
    ARM64|arm64|aarch64) printf 'arm64\n' ;;
    *) printf '%s\n' "$1" | tr '[:upper:]' '[:lower:]' ;;
  esac
}

normalize_path() {
  if command -v cygpath >/dev/null 2>&1; then
    cygpath -u "$1" 2>/dev/null && return
  fi
  printf '%s\n' "$1"
}

normalize_windows_path() {
  if command -v cygpath >/dev/null 2>&1; then
    cygpath -w "$1"
  else
    printf '%s\n' "$1"
  fi
}

spx_binary_name_for_platform() {
  case "$1" in
    windows) printf 'spx.exe\n' ;;
    macos|linux) printf 'spx\n' ;;
    *)
      log_error "Unsupported platform: $1"
      return 1
      ;;
  esac
}

assert_macos_binary_arch() {
  local binary_path="$1" expected_arch="$2" actual_archs

  if ! command -v lipo >/dev/null 2>&1; then
    log_error "Lipo command is required to verify macOS binaries"
    exit 1
  fi

  actual_archs="$(lipo -archs "$binary_path" 2>/dev/null | tr -s '[:space:]' ' ' | sed -e 's/^ //' -e 's/ $//')"
  if [ -z "$actual_archs" ]; then
    log_error "Failed to inspect macOS binary architecture: $binary_path"
    exit 1
  fi

  case " $actual_archs " in
    *" $expected_arch "*)
      log_success "Binary architecture matches macOS target: $actual_archs"
      ;;
    *)
      log_error "Binary architecture mismatch for macOS (expected $expected_arch, got $actual_archs)"
      exit 1
      ;;
  esac
}

assert_binary_arch() {
  local binary_path="$1" platform="$2" arch="$3" description format machine

  if ! command -v file >/dev/null 2>&1; then
    log_error "File command is required to verify binary architecture"
    exit 1
  fi

  description="$(file "$binary_path")"
  log_info "Binary architecture: $description"

  case "$platform/$arch" in
    linux/x64)     format='ELF 64-bit'; machine=x86-64 ;;
    linux/x86)     format='ELF 32-bit'; machine='Intel 80386' ;;
    linux/arm64)   format='ELF 64-bit'; machine='ARM aarch64' ;;
    windows/x64)   format='PE32+ executable'; machine=x86-64 ;;
    windows/x86)   format='PE32 executable'; machine='Intel 80386' ;;
    macos/x64)
      assert_macos_binary_arch "$binary_path" "x86_64"
      return
      ;;
    macos/arm64)
      assert_macos_binary_arch "$binary_path" "arm64"
      return
      ;;
    *)
      log_error "Unsupported binary architecture target: $platform/$arch"
      exit 1
      ;;
  esac

  [[ $description == *"$format"*"$machine"* ]] && return
  log_error "Binary architecture mismatch for $platform/$arch"
  exit 1
}
