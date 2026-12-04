# `spx buildlauncher`

`spx buildlauncher` creates a self-contained host launcher without starting
Godot and without building or running an XGo project driver.

```sh
spx buildlauncher --path ./game
spx buildlauncher --path ./game -o ./bin/game
```

The default output is `./game/.builds/game` (with `.exe` on Windows). A
relative `-o` path is resolved from the current directory. The command builds
in a private staging directory beside the requested output and atomically
replaces the old file only after validation. The output cannot overwrite SPX
project sources, project configuration, module metadata, selected bridge
sources, or the pack directory.

The command reads `gox.mod` from the active Go module root, falling back to
`gop.mod` only when `gox.mod` is absent. The last project that declares `.spx`
as a project or work class must specify an entry point and a `pack`.

The game directory must contain exactly one project file. A declaration
naming `main.spx` requires that file. With `class -embed *.spx SpriteImpl`,
other `.spx` files are work classes. If the project uses `*.spx` and its
work class uses `*.actor`, two `.spx` files conflict even when one is
named `main.spx`.

The launcher includes the selected metadata file and every file under the
pack directory. At the top level it includes the framework's classfiles
and all `.xgo`, `.gop`, and `.gox` files.

The bridge is built from the spx module selected by the active Go graph,
whether it comes from the module cache, the main module, or a local
replacement. No local XGo driver is required.
The command freezes `GOWORK` and `GOFLAGS` for the invocation and verifies the
module selection and graph metadata before and after both Go builds. The built
bridge and payload are content-digested.

An explicit `SPX_RUNTIME_LOCAL_MANIFEST` or `SPX_RUNTIME_ASSET_DIR` takes
priority and fails closed. Otherwise, the command uses the verified release
cache and download first. When the selected SPX module is a source checkout,
an unpublished runtime or failed acquisition falls back to one local installation.
An absolute `SPX_BIN` takes precedence. Otherwise, the launcher uses the running
CLI's custom directory if `make install` registered it for the selected checkout.
All other source checkouts use their own `.spx/bin`.

The launcher checks the local manifest in `.spx-runtime/` under the selected
directory before looking for the pair directly. Both files must be regular,
non-symlink files and are hashed again before packaging. If they are missing,
run `make dev` in the SPX checkout; `buildlauncher` never starts a Godot build.
Set `SPX_RUNTIME_OFFLINE=1` to skip network access and use cache/local fallback.
