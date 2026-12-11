# SPX Debug for VS Code

Set a line breakpoint in a saved `.spx` or `.xgo` script and run its game in the desktop SPX interpreter. Select a frame in Call Stack to inspect the script variables captured for that invocation. Press F5 to continue.

## Install from this checkout

Run `make install` at the SPX repository root to build the CLI and native interpreter bridge from the same revision. Put the resulting `spx` on the editor's PATH or set `spxDebug.executable` to its absolute path in VS Code User Settings. For a CLI built without an embedded runtime, debugging uses the complete runtime beside the selected `spx` first, then checks `GOPATH/bin`. For a remote window, use the Remote settings on the host running SPX. The CLI, GDB and LLDB paths are machine settings.

If the runtime pinned by your checkout has yet to be published, build it from source using the [engine and module development instructions](https://github.com/goplus/spx/blob/dev/docs/en/dev/engine/cmd_make.md#engine-and-module-development).

Package the extension with Node.js and install the VSIX:

```sh
cd tools/vscode-spx-debug
mkdir -p dist
npx --yes --package @vscode/vsce@3.7.1 vsce package --no-dependencies --out dist/spx-debug.vsix
code --install-extension ./dist/spx-debug.vsix
```

## Launch a project

To open this repository with the **SPX: Run current project** and **SPX: Attach to spx run** configurations ready, open `tools/vscode-spx-debug/spx-debug.code-workspace` in VS Code.

Open the game folder or the SPX repository. For example, open `tutorial/00-Hello/Calf.spx`, click the gutter next to `say "Hello XGo"`, and press F5. If you also use the XGo extension, its language features stay active in `.spx` and `.xgo` files. Select **SPX** if VS Code asks which debugger to use. The extension finds the nearest game directory above the active script containing `assets/index.json` or `assets/index_pack.json`.

To run the same game regardless of the active file, add a configuration to `.vscode/launch.json`:

```json
{
  "version": "0.2.0",
  "configurations": [{
    "name": "Hello",
    "type": "spx",
    "request": "launch",
    "projectDir": "${workspaceFolder}/tutorial/00-Hello",
    "headless": false
  }]
}
```

## Attach to a game started in the terminal

Run `spx run --debug --path tutorial/00-Hello` from the repository root. Set a breakpoint in that same project's source. Choose **SPX: Attach to spx run** from the Command Palette and paste the one-time pairing code printed by the CLI. The code includes the port (default 4711) and is valid for one editor connection. Other DAP clients can send the token after the slash in the `pairingToken` field of their `attach` request. The game starts after the editor sends its breakpoints. Use `--debug-port 0` to request an available port. Disconnecting the editor releases a paused script. The terminal shows the running game's output and accepts Ctrl+C to stop it.

## Use the debug toolbar

| Control | What happens |
| --- | --- |
| Step Over (F10) | Run the current line. Pause at the next executable script line in the same invocation or its caller. |
| Step Into (F11) | Enter a script function called on the current line. A call implemented entirely in the engine runs until control reaches script source again. |
| Step Out (Shift+F11) | Finish the current script invocation and pause in its script caller. From an event with no script caller, run until a breakpoint or the end of the game. |
| Restart (green arrow) | Start the game again from the beginning with the same breakpoints. This also works when attached to `spx run --debug`. |

For example, set a breakpoint on `wait 0.3` in `tutorial/05-Animation/Bullet.spx`. At that stop, press F10 to reach `clone`. Click Restart to run the game again and hit the same breakpoint. Any enabled breakpoint can interrupt a step, including one set in a different sprite's event handler.

A script breakpoint pauses before the statement on that line executes. For example, F11 on a call can enter a function whose only statement is `return 42`. At `n++`, Variables shows the current value of `n`. Press F10 to execute the increment. A loop header can stop again on the next iteration. A `case` line stops when its branch is selected, with any received values in scope. The debugger tracks each invocation on its goroutine and excludes time spent paused from that coroutine's execution budget.

## Inspect script values

At a breakpoint, select a script frame in **Call Stack**. **Variables** shows the bindings in scope for that call. Hover and **Watch** read the same snapshot, including displayed fields and array or slice elements such as `values[1]`. An event started by the engine can have a single script frame.

Sprite and stage fields appear by their script names. In `tutorial/03-Clone/Calf.spx`, stop on `step 50` after clicking the sprite. The first clone shows `id = 1` and `gid = 1`. Each clone owns its `id`, and all clones share the stage's `gid`. Expand `this` or watch `this.id` to read a field when a local variable shadows it.

A binding marked `<unavailable>` has no reliable value at this instruction. A script breakpoint pauses one goroutine. The debugger skips live reads when it cannot rule out concurrent changes, and only follows pointers, slice elements and map entries when their storage is known to be private. At a Go host breakpoint, select a Go frame to inspect its receiver, arguments and local variables.

## Break in SPX Go source

Build from the SPX checkout you want to debug. The following command includes Go source line information in the native bridge and disables optimization and inlining for the SPX and ixgo packages.

```sh
SPX_GO_DEBUG=1 make install
```

Install this checkout's VSIX and start a new script session. The host debugger attaches to the engine that is running that session.

| Platform | Debugger and setup |
| --- | --- |
| macOS | The debug build installs `spxgodebug` next to `spx`. It uses Delve with Apple's debugger tools and loads the Go symbols from the mapped dylib. |
| Linux | The debug build installs `spxgodebug` and uses Delve's native backend. The helper starts the engine as a descendant so late attach works with the usual parent-only ptrace policy. Containers must allow debugging processes they run. |
| Windows x64 | Install the MSYS2 UCRT64 GDB with `pacman -S mingw-w64-ucrt-x86_64-gdb`. Put its `bin` directory on PATH or set `spxDebug.gdbPath` to the absolute path of `gdb.exe`. The extension uses GDB's Python DAP support to inspect the loaded Go DLL. The debug install records its Go toolchain so GDB can display Go strings and slices. |

Use the same SPX installation for the terminal and the editor. To use LLDB for direct attachment, set `spxDebug.lldbDapPath` to the absolute path of `lldb-dap`. When a Linux engine provides a supervised Delve connection, the extension uses it and tells you if you have configured LLDB.

1. Set a Go breakpoint in `sprite_clone.go` on `dest := createRuntimeClone(src)`. Open `tutorial/05-Animation/Bullet.spx`, set a script breakpoint on `clone` and press F5.
2. When the script stops, run **SPX: Attach to Go Host** from the Command Palette. On Windows, GDB first pauses at attach. Press F5 in the Go host session to resume the engine. In **Run and Debug → Call Stack**, select the paused script session and press F5. The **SPX: Go Host** session stops in `doClone`.
3. Select the Go session to step through native code or press F5 to resume it. Script breakpoints remain active. Restarting the script creates another engine process. Run the attach command again for that process.

On macOS, disconnecting while paused at a Go breakpoint can cause the engine to exit. To keep debugging the script, resume the Go session, wait for the next script breakpoint, then disconnect the Go session.

For `tutorial/00-Hello`, pause at `say "Hello XGo"` and attach the host debugger. Continue the script to a Go breakpoint in `sprite_bubble.go` on `token := p.sayOrThink(word, ui.StyleSay)`. In the Go host session, expand the receiver `p` or inspect `word` and `seconds`. This call passes the string `"Hello XGo"` and the timeout `-1`. Select an ixgo frame to inspect its Go variables.

The attach command also works while the engine is running. On macOS and Linux, the default debugger maps Go modules in the debug build to the source directories open in VS Code. This supports symlinks and a second checkout at a different path. Open the revision used to build the bridge so the source lines match. For an ixgo checkout, open its folder or set a breakpoint in its Go source before attaching. When using LLDB, the Go variable types it can display depend on its Go language support.

### Run the desktop acceptance test

On Linux, macOS (including Intel), or Windows x64 with the MSYS2 UCRT64 shell and GDB on PATH, run `SPX_GO_DEBUG=1 make install`, put `$(go env GOPATH)/bin` on PATH, then run `bash tools/vscode-spx-debug/test/vscode.sh` from the repository. Linux requires a display or `xvfb-run -a`. The test installs the packaged VSIX in a temporary VS Code profile, stops on `clone` in the animation tutorial, attaches to its Go host, and breaks inside `createRuntimeClone` to read the source sprite name and the pending clone count through the local `shapes` variable. It restarts the script and repeats the checks against the new game process.
