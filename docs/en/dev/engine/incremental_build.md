# Incremental local builds

Run the smallest command that covers your changes in the SPX checkout.

| Command | Scope |
| --- | --- |
| `make install` | CLI and native bridge. Uses the installed desktop engine and pack by default, including local builds. |
| `make install WEB=1` | Also prepares Web support and installs the WASM interpreter and browser files. |
| `make dev` | Builds the full stack from source. A host editor build also runs the SPX module tests. |

The commands share tool build records in each worktree. After `make dev`, running `make install` with the same inputs skips the tool builds. Adding `WEB=1` keeps up-to-date native tools. Installation works without a Godot source checkout. When embedding the desktop runtime, changes to either the engine or the pack rebuild the CLI. The installer can fetch missing files.

The log lists steps marked for rebuild. If nothing changed, it reports `all steps up to date`. Starting a demo does not trigger a development build.

| Change | Work on the next `make dev` |
| --- | --- |
| Browser scripts or runner page in `cmd/ispx/web` | Sync browser files, keeping the existing WASM and its compressed copy |
| Go code used only by the Web interpreter | Build WASM, remove stale compressed WASM and install matching browser files |
| CLI-only Go code outside the export packages | Build the CLI with the installed native bridge |
| Native bridge Go code | Rebuild the bridge and CLI |
| Shared Go dependency | Rebuild the Go targets that import it |
| Project template resources or exporter code, including helpers in `cmd/spx/internal/command` and `cmd/spx/internal/util` | Export the desktop pack and Web assets and refresh the CLI |
| `MODE` or `WEB_LINK_OPTIMIZE` | Build and export only if the selected mode has no matching template or its inputs changed |
| Missing or changed Web export files, including audio worklets | Export Web assets again |
| Godot source, its local `custom.py`, or SPX module source | Rebuild the editor and templates, run module tests, export assets and refresh the CLI |

Each worktree records the last successful build in `.spx/dev.json`. Checks cover file contents, installed outputs, the selected Go sources from `go list`, and local edits in the pinned Godot checkout. A missing or changed output reruns its step and dependent steps. A failed run leaves the last successful record intact.

After replacing a compiler or SDK in place, add `FORCE=1` to rerun the selected steps. For example, `make install FORCE=1` rebuilds native tools while keeping Web and engine build records. Use `make install WEB=1 FORCE=1` to include the Web tools, or `make dev FORCE=1` to rerun the full workflow and module tests. Go and SCons can still reuse their own caches. See the [build command guide](cmd_make.md) for focused targets.
