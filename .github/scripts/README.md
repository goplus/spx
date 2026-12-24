# Automation layout

| Directory | Responsibility |
| --- | --- |
| `.github/workflows/` | Workflow triggers, jobs, permissions, and artifact transport |
| `.github/actions/` | Reusable step composition in `action.yml` |
| `.github/cmd/` | Go command packages, each with its own `main.go` and tests |
| `.github/scripts/ci/` | Source checks, test runners, coverage, and shared test helpers |
| `.github/scripts/setup/` | Build tool setup and OS dependencies |
| `.github/scripts/runtime/` | Lock snapshots and runtime pack builds |
| `.github/scripts/release/` | Version bumps, release planning, assembly, and publication |
| `.github/scripts/npm/` | npm package preparation and publication |
| `.github/scripts/standalone/` | Native package preparation and verification |

Python owns release and npm orchestration, CI result policies, and bootstrap
validation. It parses JSON and prepares npm archives with the standard library;
the npm publisher owns package preparation in the same module. Shell scripts
run platform build/test tools and prepare OS environments. Go commands reuse
the repository's Go libraries through the root `go.mod`; run them as packages, for example
`go run ./.github/cmd/runtime-version --json`. There is no command dispatcher or
extra module to maintain.

Script filenames describe an operation and its subject in `snake_case`;
workflow filenames use the same convention. Action and Go command directories
use `kebab-case`. A domain directory supplies context: `release/assemble.py`,
`runtime/lock_snapshot.py`, and `setup/install_linux_dependencies.sh`.
Tests stay beside the implementation they exercise.

The public bootstrap entry point is `runtime/build_contract.py`. Godot workflows
fetch only that file and the runtime lock before checking out the module. Keep it
self-contained; its tests live beside it in `runtime/build_contract_test.py`.
Changes to this path must be coordinated with the Godot consumers.

## Workflow and action responsibilities

| Entry point | Responsibility |
| --- | --- |
| `ci.yml` | Select the runtime path, enforce the CI gate, and upload Go/C++ coverage before requesting combined checks |
| `check_source.yml` | Check generated source, syntax, contracts, and native/Web tests |
| `build_go.yml` | Build Go on each OS and test platform-specific behavior |
| `build_web.yml` / `test_godot_module.yml` | Build with a published Web runtime / test the current module against locked Godot and produce the C++ coverage artifact |
| `run_spxbench_suite.yml` | Check the current Web bundle against recorded spxbench baselines for CI and release dry runs |
| `spxbench_pr.yml` | Consume completed PR CI artifacts with trusted scripts and report the `spxbench` status on PRs targeting `dev`, including forks |
| `release.yml` | Order publication, hold the publication concurrency lock, and provide npm's top-level OIDC identity |
| `build_release.yml` | Plan the selected packages, build runtime artifacts, and require all selected jobs to succeed before assembly |
| `build_runtime_pack.yml` / `package_*.yml` | Build the runtime pack / package selected products |
| `publish_npm.yml` | Publish a verified release bundle or build and publish the requested development commit |

`setup-toolchain` installs the Go version in the runtime lock. Builds and
tests that use XGo request the locked XGo version with `xgo: 'true'`.
`setup-buildctl` builds the current checkout and returns its executable path.
`build-web-bundle` and `package_native.yml` own their toolchain preparation and
product commands. Platform workflows own runner selection, OS dependencies,
and artifact transport. Actions call scripts in the owning domain; setup logic
lives in `scripts/setup/`, while product logic lives in `scripts/standalone/`
or in Go commands. Actions contain no separate script implementations.
`install-linux-dependencies` supports `web` and `native` builds and a `multilib`
profile for 32-bit binding tests. All profiles share the same retries and timeouts.

Workflow filenames and job IDs use the operation and its subject. Display names
describe the actual work. Keep `release.yml` stable for npm Trusted Publishing;
artifact names and concurrency keys are interfaces, so update every producer and
consumer together when changing them.

## Tests and coverage

- Install Python test dependencies with `python3 -m pip install -r .github/scripts/ci/requirements.txt`
  (use a virtual environment locally), then run `python3 .github/scripts/ci/test_python.py`.
  It runs each `*_test.py` script under `.github/scripts` in a separate process
  with a shared import environment. Pass
  individual test paths to run a subset. YAML tests parse structure; release
  behavior tests execute the same scripts as CI with fixture tools.
- Source checks run pinned actionlint, Bash syntax checks and ShellCheck
  on scripts under `.github/actions` and `.github/scripts`.
  CI and release both run `bash .github/scripts/ci/check_generated.sh` to regenerate
  bindings and runtime files, including the SPX and Scratch compatibility
  `export.types` snapshots. Run it in a clean worktree because generation can
  overwrite local edits. The check fails if any tracked changes or non-ignored
  untracked files remain anywhere in the repository.
- `ci/test_go.sh` runs native Go tests in the root module and forwards Go test arguments.
  Its optional leading `--cover` flag uses the selected test packages as the `-coverpkg` list.
- `ci/test_go_coverage.sh <suite>` runs the `web`, `web-process`, `tools`, `codegen`, `native`, `macos`, or `windows` suite with atomic coverage. Web suites select `js/wasm` and the Go WebAssembly executor automatically. After all tests succeed, `compact-coverage` merges duplicate blocks in each profile, retaining zero-hit blocks and summing execution counts. Only then does the script report the profiles as newline-separated paths through the `coverage` step output when `GITHUB_OUTPUT` is set.
- `web` includes `cmd/ispx` and `pkg/ispx` in `coverage-web.out`. It also runs
  host-independent engine lifecycle tests in `coverage-web-engine.out`,
  including the public Web exit path and repeated resets. Full engine startup tests
  require a Godot JavaScript host and are not part of this Node suite.
- `native` runs the selected root-module packages with cross-package
  instrumentation, producing `coverage.out`. Both testing and
  instrumentation reuse `ci/test_go.sh`'s package selection, which excludes examples,
  tutorials, and generated interpreter packages. It also runs the root and engine packages
  with `packmode`, producing `coverage-packmode.out`. Generated files in selected
  packages remain in the profiles; `.github/codecov.yml` applies file exclusions when reporting.
- `macos` and `windows` require their native OS and run targeted platform tests. macOS covers child toolchain environments, local Homebrew JDK/Brotli fixtures, and CLI permission repair; Windows covers command lookup, replacement, tool setup, and process locks. They neither install real tools nor download SDKs.
- `tools` tests every automation command with `go test ./.github/cmd/...` and
  produces one `coverage-tools.out`, including `internal/release` calls made by the CLI tests. Root `go test ./...` does not discover
  `.github` packages.
- `check_source.yml` owns Linux/Web/tooling suite ordering. `build_go.yml` runs the targeted native suites in its existing macOS/Windows build jobs. Both save profiles as Actions artifacts using the test runner's outputs. Release source checks keep Go coverage collection disabled; release assembly independently downloads only runtime, Web, and standalone artifact namespaces.
- `test_godot_module.yml` verifies the locked Godot checks and produces
  `coverage-spx-cpp`. The final `ci.yml` gate validates the selected runtime
  path, collects all required reports, uploads them under separate `go` and
  `cpp` flags, and requests combined Codecov checks. Report delivery must
  succeed. The `cpp` flag carries forward coverage when the published-runtime
  path skips module tests. See [coverage](../../CONTRIBUTING.md#go-coverage) for
  report scope, retention, and baseline requirements.

## Automation boundaries

- Workflows own scheduling, permissions, source identity, and artifact transport.
  Release scripts own input and publication policy. Runtime compatibility and
  exact SPX asset identity remain separate policies; npm must succeed before an
  SPX draft becomes public. The top-level `release.yml` retains its npm OIDC
  identity and publication concurrency group.
- Release planning validates inputs and selects platforms in one invocation,
  before runtime resolution. The npm publisher derives its version and dist-tag
  from `RELEASE_VERSION`: an empty value selects the development version policy.
  CI gates read GitHub's `needs` JSON directly, without separate result aliases.
- `build-web-bundle` uses `buildctl setup web --export-bundle` to prepare assets,
  install tools once, export the template, and export the bundle. Standalone
  `buildctl runtime export-web` still installs its tools. Both paths share the
  same export implementation and keep explicit mode/asset-source inputs.
- `release/plan.py` selects Linux x64, Windows x64, and both macOS architectures
  (x64 and arm64) for the `package_native.yml` matrix according to `platforms`.
  Web-only dry runs and runtime publication skip the native workflow. A failed
  native target blocks assembly while the other matrix jobs finish independently.
- Each native job prepares, packages, verifies, and uploads one standalone ZIP.
  Assembly expects the filenames derived from the same planned artifact names.
  Smoke tests use a fresh GOPATH and executable directory while retaining Go
  compiler caches. ZIP metadata is normalized; this does not promise that an
  entire native build is reproducible.
- Assembly validates the complete expected asset set inside the selected release
  namespaces. Diagnostic and coverage artifacts stay outside that input set;
  missing, duplicate, or extra release files still fail validation.
  `runtime-manifest --revision HEAD` derives provenance from one resolved commit;
  Python supplies the asset set without calculating or relaying Git fingerprints.
- Changes to runtime inputs or their fingerprint selectors can invalidate
  published runtime reuse. In particular, export dispatch is part of pack-source
  identity, and moving the buildctl setup script changes build-recipe identity.
  Follow the version migration policy in the release guide rather than
  weakening fingerprints or replacing published assets. Cross-repository export
  smoke and candidate artifact promotion remain separate changes.
