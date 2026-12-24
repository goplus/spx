#!/usr/bin/env bash
# Run the same Go tests with or without coverage. Local runs collect by default.
set -euo pipefail

cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../../.."

repo_root="$PWD"
coverage_files=()
collect_coverage="${COLLECT_COVERAGE-true}"
case "$collect_coverage" in
  true|false) ;;
  *) echo "COLLECT_COVERAGE must be true or false" >&2; exit 1 ;;
esac

run_profile() {
  local profile="$1" runner="$2" coverage_option="$3"
  shift 3
  if [ "$collect_coverage" = true ]; then
    set -- ${coverage_option:+"$coverage_option"} "-coverprofile=$profile" -covermode=atomic "$@"
    local report_path="$PWD/$profile"
    coverage_files+=("${report_path#"$repo_root"/}")
  fi
  "$runner" "$@"
}

go_test() {
  go test "$@"
}

run_tests() {
  local profile="$1"
  shift
  run_profile "$profile" go_test '' "$@"
}

run_web_tests() {
  local profile="$1" goroot
  shift
  goroot="$(go env GOROOT)"
  local -x GOOS=js GOARCH=wasm
  # Go parses -exec as a command line, so preserve quotes around the path.
  run_tests "$profile" "-exec=\"$goroot/lib/wasm/go_js_wasm_exec\"" "$@"
}

run_386_tests() {
  local -x GOOS=linux GOARCH=386 CGO_ENABLED=1
  run_tests coverage-native-386.out -v ./internal/gdengine/binding/native
}

require_native_platform() {
  local expected="$1" host target
  host="$(go env GOHOSTOS)"
  target="$(go env GOOS)"
  if [ "$host" != "$expected" ] || [ "$target" != "$expected" ]; then
    echo "This Go test suite requires a native $expected runner (host=$host, target=$target)" >&2
    exit 1
  fi
}

case "${1:-}" in
  # These focused suites complement the Linux suite without repeating all tests.
  macos)
    require_native_platform darwin
    run_tests coverage-buildctl-macos.out -v \
      -run '^Test(CommandRunnerRepairsMacOSGoToolchainForChild|CommandRunnerRunCommandReturnsEnvironmentError|ConfigureCurrentMacOSGoToolchainEnv|CurrentBuildEnvReturnsIndependentCopy|SetupJDKWithHomebrewFixture|CompressWasmArtifactsInstallsBrotli|BrotliLinuxInstallRejectsMissingReleaseAndTools)$' \
      ./internal/cmd/buildctl/shared ./internal/cmd/buildctl/tool ./internal/cmd/buildctl/runtimecmd
    run_tests coverage-command-macos.out -v \
      -run '^Test(PrepareEditorReportsPermissionRepairFailure|ExportWebUsesInstalledRuntimeWithoutProjectBuild)$' ./cmd/spx/internal/command
    run_tests coverage-launchpack-macos.out -v \
      -run '^Test(BuildLauncherEndToEnd|CompileLauncherReportsDarwinSigningFailure)$' ./internal/launchpack
    ;;
  windows)
    require_native_platform windows
    run_tests coverage-buildctl-windows.out -v \
      -run '^Test(Windows.*|DownloadFileReplacesExistingDestination|SConsEnvironmentCommands|SetupJDKWindowsRequiresManualInstallation)$' \
      ./internal/cmd/buildctl/shared ./internal/cmd/buildctl/tool
    run_tests coverage-engine-windows.out -v \
      -run '^Test(DetectStaleEngineBuildLockProtectsLivePID|EngineBuildLockRecoversExitedPID|EngineLockWaitsForActiveOwner|FetchEngineAssetWithAliasedDestination)$' \
      ./internal/cmd/buildctl/engine
    run_tests coverage-fileutil-windows.out -v \
      -run '^Test(ReplaceRegularFile|ReplaceFile|WindowsPath|WriteFileAtomic)' ./internal/base/fileutil
    run_tests coverage-command-windows.out -v \
      -run '^Test(ResolveLauncherOutput(LongPath|RejectsSymlinkParentAndTarget|RejectsJunction)|Init(WithUnavailableRuntimeCache|Lock.*|SourceLinkMatchesNativeOpen|PreservesScaffoldLinks|RollbackKeeps(BackupUntilRestored|ReplacementDirectory))|ExportWebUsesInstalledRuntimeWithoutProjectBuild)$' \
      ./cmd/spx/internal/command
    run_tests coverage-interpsession-windows.out -v \
      -run '^Test(PrepareSession|ReplaceRootFile.*)$' ./internal/interpsession
    run_tests coverage-runtimebundle-windows.out -v \
      -run '^Test(CacheDefaultPermissionsProtectNestedFilesAndRepair|CacheUsesConfiguredWindowsPermissions|WindowsPrivateDACLIsAppliedAtCreation|AcquireCreatesProtectedWindowsCache|VerifyPrivateSecurityDescriptor.*)$' \
      ./internal/runtimebundle
    run_tests coverage-launchpack-windows.out -v -run '^TestGoBuildCommand$' ./internal/launchpack
    ;;
  web)
    run_web_tests coverage-web.out -timeout=1m \
      . ./fs/... ./internal/core/project \
      ./internal/gdengine/binding/web ./internal/gdengine/impl \
      ./internal/engine/wrap ./internal/engine/coroutine ./internal/engine/platform \
      ./pkg/ispx ./cmd/ispx
    # These engine tests run in Node without a Godot host.
    run_web_tests coverage-web-engine.out \
      -run '^Test(RequestExitStopsManagedCallerOnWeb|ResetWebRuntime.*|DrainAndReleaseGame.*|SetAssetDirSelectsOneRoot)$' \
      ./internal/engine
    ;;
  web-process)
    run_web_tests coverage-web-process.out \
      -run 'UnsupportedPlatform|^Test(RunCommand|MaterializeComponent)|^Test(RunRejectsInvalidInput|PrepareLinuxRuntimePackAssetsRejectsInvalidInputs|ProcessStatusSuccess|RunRejectsInvalidPayload|RunContextRejectsInvalidContext|ContextWriter)$' \
      ./internal/cmd/buildctl/engine ./internal/base/processsupervisor ./pkg/launcher ./internal/launchpack
    ;;
  codegen)
    cd internal/cmd/codegen
    run_profile coverage.out go_test -coverpkg=./... ./...
    ;;
  tools)
    # Runtime CLI tests exercise release validation across the package boundary.
    run_profile coverage-tools.out go_test -coverpkg=./.github/cmd/...,./internal/release -v ./.github/cmd/...
    ;;
  native)
    run_profile coverage.out .github/scripts/ci/test_go.sh --cover -v
    run_tests coverage-packmode.out -v -tags packmode . ./internal/engine
    ;;
  native-386)
    run_386_tests
    ;;
  *)
    echo "Unknown Go test suite: ${1:-}" >&2
    exit 1
    ;;
esac

if [ "${#coverage_files[@]}" -eq 0 ]; then
  exit 0
fi

# Cross-package profiles repeat blocks across test binaries. Compact before upload.
cd "$repo_root"
# The profile processor runs on the host even when callers export a Web target.
host_os="$(go env GOHOSTOS)"
host_arch="$(go env GOHOSTARCH)"
GOOS="$host_os" GOARCH="$host_arch" go run ./.github/cmd/compact-coverage "${coverage_files[@]}"

if [ -n "${GITHUB_OUTPUT:-}" ]; then
  printf '%s\n' 'coverage<<COVERAGE_PATHS' "${coverage_files[@]}" 'COVERAGE_PATHS' >> "$GITHUB_OUTPUT"
fi
