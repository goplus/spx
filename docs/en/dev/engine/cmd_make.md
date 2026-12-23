# SPX Build Command Guide

The root `Makefile` is the stable, user-facing build interface. It builds and invokes the repository-local `./.bin/buildctl` binary as needed, so normal development should start with `make` commands.

`buildctl` is the lower-level orchestration interface used by the Makefile, CI, and build-system debugging. Its commands are documented below for maintainers, but they are not the primary user workflow.

## Quick start

Install the CLI and desktop runtime, then run a demo. The first Web preview prepares missing Web components.

```sh
make install
make list-demos
make run DEMO_INDEX=2
make runweb DEMO_INDEX=2
make stop
```

To prepare desktop and Web together, run `make install WEB=1 MODE=normal`. For Web only, use `make setup-web MODE=normal`.

For changes to the engine or SPX module, build the development stack from source.

```sh
GODOT_SRC=/absolute/path/to/godot make dev MODE=normal
```

Run `make help` for everyday commands or `make help-advanced` for the full list. Both work without Go. Make builds the local `buildctl` tool on demand.

## Primary commands

| Command | Description |
| --- | --- |
| `make install` | Update the CLI and desktop runtime, then register this worktree with the shared `spx` command. |
| `make install WEB=1 MODE=...` | Also prepare the Web engine, WASM interpreter and browser files for one mode. |
| `make setup` | Set up the published host editor and desktop runtime. |
| `make setup-web MODE=...` | Prepare a Web-only installation for one mode. |
| `make build-wasm` | Rebuild the Web interpreter and update browser files. |
| `make dev MODE=...` | [Build changed components](incremental_build.md) from source. Use `FORCE=1` to rerun every step. |
| `make doctor` | Check the build configuration and report the selected CLI. |
| `make download` | Download the host runtime. Use `PLATFORM=web`, `PLATFORM=android` or `PLATFORM=ios` to fetch a platform template instead. |
| `make build-editor` | Build the host editor from source. |
| `make build-desktop` | Build the host desktop template and runtime pack from source. |
| `make build-web MODE=...` | Build a Web template and matching runtime from source. |
| `make build-android` | Build the Android template from source. |
| `make build-ios` | Build the iOS template from source. |

Use `setup` and `setup-web` when prebuilt locked assets are sufficient. Use `dev` or a focused `build-*` target when changing Godot, `godot_modules/spx`, generated bindings, or platform build behavior.

## Build variables

| Variable | Default | Scope |
| --- | --- | --- |
| `GODOT_SRC` | `./godot` | Godot source checkout used by `dev` and the engine `build-*` targets. |
| `SPX_MODULE_SRC` | `./godot_modules/spx` | External SPX Godot module used by engine builds and `make generate`. |
| `WEB` | `0` | Set to `1` to include Web in `make install`. |
| `MODE` | `normal` | Select the Web mode for installation, setup, builds and exports. |
| `FORCE` | Unset | Set to `1` to rerun the selected installation steps, reusing local engine assets. |
| `SPX_PREPARE_FORCE_REFRESH` | Off locally, on in GitHub Actions | Set to `1` to refresh published assets during preparation. |
| `WEB_LINK_OPTIMIZE` | Unset; inherit the module profile | Web link override for `build-web` and `dev`; `1` enables full link optimization and `0` uses fast linking. |
| `BROTLI` | Off | `make build-wasm BROTLI=1` also compresses both `ispx.wasm` and the installed `normal` engine. Run `make setup-web` first if the engine is missing. |
| `DEMO_INDEX` | `3` | Tutorial selected by demo commands. |
| `SPX_BIN` | `.spx/bin` in this worktree | Absolute path to a custom installation. |
| `PORT` | Automatic | Set a fixed port for `make runweb` (1–65535). |

Valid `MODE` values are `normal`, `minigame`, and `miniprogram`. Keep the same mode through setup, build and export. Browser previews use `normal`.

Web setup and source builds store a separate template ZIP for each mode in
the selected SPX bin directory. The generated Godot project uses this ZIP
directly. Your user-level Godot Web templates stay unchanged.

`GODOT_SRC` and `SPX_MODULE_SRC` may be absolute or relative paths. Relative paths are resolved from the SPX repository root. Prefer an absolute `GODOT_SRC` when using a Godot checkout outside this repository. Normally leave `SPX_MODULE_SRC` at its default so the repository-owned external module and its build profile remain the single module source.

`GODOT_SRC` is not needed by asset-only setup commands. It is used only when compiling an engine target from source.

## Version and profile sources

Release metadata has one current SPX version source, `internal/release/current_spx_version.go`, and one current runtime source, `internal/release/runtime.lock.json`. Runtime tags are derived as `runtime-v<runtime_version>` rather than stored independently. Project scaffolding renders the current SPX version automatically, and atomic runtime definitions are derived from immutable lock snapshots.

If Godot, `godot_modules/spx`, the toolchain, or runtime-pack output changes, use `make bump-release SPX_VERSION=v4.x.y RUNTIME_VERSION=x.y.z`; add `RUNTIME_ABI=N` only for an ABI change. The command intentionally requires a new runtime version. Reusing a public runtime for an SPX-only release remains a separate, provenance-verified release decision.

Local `buildctl` setup reads every pinned tool version from this lock and passes the locked Go toolchain to child build scripts. SPX CI installs Go and XGo from the same location without separate workflow defaults. Installer aliases such as NDK `r23c` are validated adapters derived from the full revision; an unknown mapping fails closed and never becomes a second version source. Godot SCons functional options have a different single source: `godot_modules/spx/spx_scons_profile.json`. Change shared engine feature flags in that profile instead of duplicating them in the Makefile or platform CI workflows.

Godot engine artifacts and the SPX runtime pack have separate build identities:

- Godot engine artifacts are determined by the pinned Godot commit, the `godot_modules/spx` tree (including its SCons profile), the engine toolchain, and platform-specific axes. Changes to `buildctl`, release metadata, or documentation do not invalidate the Godot compilation cache.
- `spx-runtime-assets.zip` is generated from project resources and export logic by `spx exportpack`; Go gameplay changes alone do not invalidate it. See [release input boundaries](release.md#release-version-and-integrity-boundaries) for details.

The current runtime tag publishes both asset classes atomically, so a change to either output still requires a `runtime_version` bump. Unchanged Godot engine inputs nevertheless retain their independent compilation cache and are not rebuilt merely because a version or release-orchestration file changed.

## Focused workflows

### Use one `spx` command across worktrees

Run `make install` in each worktree to keep its CLI and runtime in its own
`.spx/bin`. The first install creates a shared `spx` launcher in Go's `GOBIN`
or the first `GOPATH` entry's `bin` directory. Later installs reuse the launcher.
Put that directory first on `PATH`.

```sh
make install
spx which
spx doctor
```

The launcher checks these locations in order.

1. The absolute installation directory in `SPX_BIN`, if set.
2. The SPX worktree containing the target project.
3. The SPX worktree containing the current directory.
4. The first registered worktree, unless you changed the default with `spx use`.

Set the default with `spx use` in a registered worktree or
`spx use /path/to/spx` from elsewhere.
`spx which` prints the selected executable. `spx doctor` checks its runtime
files. Use `spx doctor --mode normal` for the standard Web runtime alone.

`make install-global` installs a standalone CLI in Go's bin directory.
It ignores `SPX_BIN` and refuses to overwrite the launcher. If a standalone
`spx` already exists, `make install` warns and leaves it in place. To switch
to the launcher, move the standalone CLI aside and rerun `make install` in
each worktree. The Make targets and `./.spx/bin/spx` work even if registration fails.

Repeat `make install` after editing the CLI or native bridge. Add `WEB=1`
to update Web components too. `make install WEB=1 FORCE=1` reruns the install
steps and exports Web assets using the available local editor and template.
Use `SPX_PREPARE_FORCE_REFRESH=1 make setup-web` to fetch published Web assets again.

`./.bin/buildctl env bin-dir` shows the directory that `make clean-assets`
cleans. For custom installations, keep `SPX_BIN` consistent within each
worktree and distinct across worktrees.

### Web development

Web previews require Python 3. From the checkout root, try the Hello demo.

```sh
spx runweb tutorial/00-Hello
spx stopweb tutorial/00-Hello
```

In a game directory, just run `spx runweb`. The CLI reuses a running preview
for that project. New previews try port 8106, then an available port. To
request a specific port, use `spx runweb --port 8107` or `make runweb PORT=8107`.
An occupied explicit port returns an error. Add `--no-browser` to `spx runweb`
to print the URL without opening a tab.

Use `spx stopweb` in the game directory to stop one preview. `make stop`
stops previews for the current worktree. `make stop-all` stops SPX previews
across all worktrees.

If the standard Web engine or interpreter is missing or incomplete,
`spx runweb` prepares it on demand in the selected worktree's `.spx/bin`.
This also works for external games. Automatic setup skips other worktrees
and custom installations. For a custom `SPX_BIN`, run `make install WEB=1`
with that path set. To update only the interpreter and browser files, run
`make build-wasm`.

Local builds and ordinary CI inherit `web_link_optimize=no` from `godot_modules/spx/spx_scons_profile.json`, using fast linking by default. Enable full optimization when measuring artifact size, loading speed, or runtime performance:

```sh
make build-web MODE=normal
make build-web MODE=normal WEB_LINK_OPTIMIZE=1
# The full local stack also supports: make dev MODE=normal WEB_LINK_OPTIMIZE=1
```

Fast linking retains C/C++ compilation optimization but uses `-O1` for the final link to skip Binaryen optimization and JS/Wasm minification. Artifacts may be larger and run slower. Switching the setting reuses object files and only requires relinking; both settings use the same output paths.

For direct `buildctl build web` or `buildctl build dev` commands, use `--web-link-optimize` to enable full optimization or `--web-link-optimize=false` to disable it. An omitted flag inherits the profile; an explicit flag takes precedence.

Release and dry-run workflows override the profile with `web_link_optimize=yes` to retain full optimization.

The `- ok` after a `symbol_lists/...` log means the symbol cache was generated. A subsequent pause usually occurs during linking or WASM optimization. Run `EMPROFILE=2 make build-web WEB_LINK_OPTIMIZE=1` to inspect timings for stages such as `link` and `wasm_opt`.

### Engine and module development

```sh
GODOT_SRC=/absolute/path/to/godot \
SPX_MODULE_SRC=./godot_modules/spx \
make dev MODE=normal
```

When the host editor needs rebuilding, `make dev` first builds it with `tests=yes` and runs the Godot SPX module tests headlessly, using the `*SPX*` test-case filter. A failing test or no registered SPX tests stops the workflow before building the runtime pack and Web assets or installing the tools.

For a narrower source build, replace `dev` with `build-editor`, `build-desktop`, `build-web MODE=...`, `build-android`, or `build-ios`.

On Linux and Windows, the Godot release preset points to the desktop runtime in the selected installation. For an existing project, run `spx editor` once to regenerate the preset. Subsequent desktop builds replace the runtime at that path.

`make build-editor`, `make build-android`, and `make build-ios` build only their engine target; they do not install the SPX CLI or download an existing runtime. Use `make install` to install the CLI, or `make dev` for the complete build-and-install workflow.

`make dev` and `make build-editor` automatically generate `GODOT_SRC/compile_commands.json` during the host editor build, using the actual compilation arguments for Godot and the external `SPX_MODULE_SRC` module. Subsequent desktop, Web, and mobile template builds leave this host compilation database intact. Run either command again after adding source files or changing build options to refresh it.

VS Code's Microsoft C/C++ extension can use this database for navigation across repositories. Add the following to `.vscode/settings.json` for the default `GODOT_SRC=./godot`. For an external Godot checkout, replace the path with its actual absolute path, such as `/absolute/path/to/godot/compile_commands.json`:

```json
{
  "C_Cpp.default.compileCommands": [
    "${workspaceFolder}/godot/compile_commands.json"
  ]
}
```

## Direct buildctl use

Direct `buildctl` calls are intended for CI, build-system maintenance, and debugging the orchestration layer. Build the cached executable first when invoking it yourself:

```sh
make buildctl

./.bin/buildctl install
./.bin/buildctl install --web normal --force
./.bin/buildctl setup host --published-runtime
./.bin/buildctl setup web --mode normal
./.bin/buildctl setup full --mode normal
./.bin/buildctl doctor

./.bin/buildctl build dev --mode normal
./.bin/buildctl build editor
./.bin/buildctl build desktop
./.bin/buildctl build web --mode normal
./.bin/buildctl build android
./.bin/buildctl build ios
```

`buildctl install` and `make install` both register the worktree with the shared launcher.
Use `buildctl install --global` or `make install-global` for a standalone CLI.
`make setup` selects the published, manifest-verified runtime pack.

## Run and export commands

```sh
make list-demos
make editor DEMO_INDEX=2
make run DEMO_INDEX=2
make runnative DEMO_INDEX=2
make rune DEMO_INDEX=2
make runweb DEMO_INDEX=2 PORT=8106

make export-pack
make export-web MODE=normal
make install-apk APK_PROJECT_DIR=tutorial/00-Hello
make stop
```

## Generation and maintenance

`make generate` regenerates native and Web bindings, runtime registration, and formatting. It reads and writes the external module selected by `SPX_MODULE_SRC`; do not edit generated files directly.

```sh
make generate
make format
```

`make clean-projects` and `make clean-assets` remove generated or installed data. Review their target scope before running them.
