# SPX Command-Line Guide

## Basic usage

```sh
spx <command> [arguments]
spx help
spx version
```

Most project commands accept `--path <directory>` and default to the current directory. The command list follows `cmd/spx/internal/command/dispatch.go`. The reserved commands `runm` and `exportbot` return a "not implemented" error and exit unsuccessfully.

## Command groups

### Project management

| Command | Description |
| --- | --- |
| `help` | Display commands, examples, and flags. |
| `version` | Display the SPX version. |
| `init [directory]` | Create an SPX project. |
| `editor` | Open a project in editor mode. |
| `clear` | Delete the generated project directory and temporary generated files. This is destructive. |
| `clearbuild` | Delete the project's `.builds` directory while preserving project files. |

### Development

| Command | Description |
| --- | --- |
| `build` | Build the current project. |
| `run` | Run in interpreted mode. |
| `debug` | Start the script debug adapter on standard input and output for an editor. |
| `runnative` | Run with the native desktop runtime. |
| `rune` | Import assets and run with the editor runtime. |
| `export` | Export a desktop package. |
| `runm` | Reserved; exits with a "not implemented" error. |

### Web development

| Command | Description |
| --- | --- |
| `buildweb` | Build the project's WASM output. |
| `runweb` | Package and serve a Web project. |
| `runwebworker` | Package and serve in Web Worker mode. |
| `exportweb` | Export the standard Web package. |
| `exportwebworker` | Export the Web Worker package. |
| `exporttemplateweb` | Export Web template assets. |
| `stopweb` | Stop the SPX Web server. |

### Platform exports

| Command | Description |
| --- | --- |
| `exportapk` | Export an Android APK. |
| `exportios` | Export an iOS package. |
| `exportminigame` | Export a mini-game package. |
| `exportminiprogram` | Export a mini-program package. |
| `exportbot` | Reserved; exits with a "not implemented" error. |
| `buildtinygo` | Build a TinyGo static library for the selected board. |

## Command details

### Create a project

```sh
spx init
spx init ./games/demo
```

### Build and run

```sh
spx build
spx build --servermode
spx run
spx run --path ./games/demo
spx runnative --path ./games/demo
spx rune --path ./games/demo
```

`run` uses interpreted mode. `runnative` requires prepared host runtime assets. `rune` uses the editor/import runtime and is useful when assets must first be imported by Godot.

### Debug a script

To debug a demo in this checkout, open the preset workspace and select the launch or attach configuration in Run and Debug. [SPX debug workspace](../../../../tools/vscode-spx-debug/spx-debug.code-workspace)

Install the SPX Debug VS Code extension and build the CLI and native interpreter bridge together with `make install`. Open a project's `.spx` or `.xgo` file, set a line breakpoint and press F5. With the entire repository open, the active script selects the demo. [Extension installation and launch configuration](../../../../tools/vscode-spx-debug/README.md)

To launch from a terminal, run `spx run --debug --path tutorial/00-Hello`, set a breakpoint on line 2 of `Calf.spx`, then use **SPX: Attach to spx run** in VS Code. Paste the one-time pairing code printed in the terminal. The default port is 4711. Pass `--debug-port 0` for an available port. Disconnecting the editor resumes the game. Press Ctrl+C in the terminal to stop it.

At a breakpoint, select a script frame in Call Stack to inspect its local variables. Watch accepts the field and index paths shown in Variables. Expand `this` to inspect the sprite and stage fields, including fields shadowed by locals. To inspect host state, set a Go breakpoint and select the relevant Go frame. Press F10 to step over a line, F11 to enter a script function, or Shift+F11 to return to its script caller. Stepping out of an outermost event handler lets the game run until it hits a breakpoint or exits. Click the green Restart arrow to start the same game again with its breakpoints.

For example, set a breakpoint on line 7 (`wait 0.3`) in `tutorial/05-Animation/Bullet.spx`. Press F10 to reach `clone` on line 8. Press F11 there to reach the `onTouchStart` registration on line 1. The host calls the clone's script `Main` to register its event handlers.

To stop in SPX's Go source, build the checkout with `SPX_GO_DEBUG=1 make install` and install its VS Code extension. Set a breakpoint in `sprite_clone.go` on `dest := createRuntimeClone(src)`. While paused at the script's `clone`, run **SPX: Attach to Go Host**. On Windows press F5 in the Go host session to continue from GDB’s initial attach stop. Select the script session in Call Stack and continue. The Go host session stops at the breakpoint. On macOS and Linux the debug build installs a Delve helper next to `spx`. On Windows x64 install the MSYS2 UCRT64 GDB and set `spxDebug.gdbPath` if it is outside PATH. Both debuggers can inspect SPX and ixgo frames. [Native debugging instructions](../../../../tools/vscode-spx-debug/README.md#break-in-spx-go-source)

### Desktop export

```sh
spx export
spx export --fullscreen
```

The host must have the matching desktop export template/runtime assets.

### Multiplayer

`runm` is reserved and returns an error without starting a server or client. The `--onlys`, `--onlyc`, and `--serveraddr` flags do not enable multiplayer until the command is implemented.

### Web

```sh
spx buildweb
spx runweb
spx runweb --debugweb
spx runwebworker
spx exportweb
spx stopweb
```

Web commands require prepared Web runtime assets. Worker exports also require worker-mode assets. Each Web export prepares its bundle in a temporary directory and publishes it to `project/.builds/web` after packaging succeeds. A packaging failure preserves the previous bundle. Source module files and other platform builds remain available.

### Android and iOS

```sh
spx exportapk
spx exportapk --install
spx exportios
```

Both commands stage project assets, build the host library, then run the initial resource import if its cache is missing. Import is a separate phase using Godot recovery mode, which skips loading GDExtensions; the host library is needed by later export steps. A cached project still rebuilds the host library. Platform-specific libraries and the final export follow.

Android export requires the Android SDK/NDK and JDK. iOS export requires the Apple toolchain and signing setup. Engine templates must match the SPX release.

### Mini-game targets

```sh
spx exportminigame
spx exportminigame -build=fast
spx exportminiprogram
```

`-build=fast` skips expensive packaging work where supported and is intended for development iterations.

## Common flags

| Flag | Description |
| --- | --- |
| `--path` | Project directory. |
| `--serveraddr` | Multiplayer server address. |
| `--controller` | Controller type name. |
| `--servermode` | Build server mode. |
| `--headless` | Run without a display. |
| `--arch` | Target CPU architecture. |
| `--onlys` | Multiplayer server-only mode (not usable while `runm` is unimplemented). |
| `--onlyc` | Multiplayer client-only mode (not usable while `runm` is unimplemented). |
| `--tags` | Go/XGo build tags; default is empty. |
| `--target` | TinyGo target board; default is `esp32`. |
| `--nomap` | Disable map-related output where supported. |
| `--install` | Install after export where supported. |
| `--debug` | For `run`, wait for an editor to connect before starting the game. |
| `--debug-port <port>` | Local port for `run --debug`. Defaults to 4711. Use 0 to select an available port. |
| `--debugweb` | Enable the Web debug service. |
| `--fullscreen` | Export in full-screen mode. |
| `--build` | Mini-game build mode: `normal` or `fast`; default is `normal`. |
| `--mode` | Web build mode: `none`, `worker`, or `minigame`; default is `none`. |
| `--movie` | Enable movie recording mode. |
| `-v` | Print verbose diagnostics. |

## Troubleshooting

If a native command cannot find the engine, run `make setup` from the SPX repository or install the correct release assets. For Web failures, prepare the same Web mode used by the command. For Android/iOS errors, first verify the platform SDK and engine template independently. Run with `-v` to expose invoked tools and artifact paths.
