# Web interpreter development

The browser assets and JavaScript tests are under `cmd/ispx/web` and `cmd/ispx/tests`.

From the repository root, run `make build-wasm` to install the Web interpreter
at `.spx/bin/ispx.wasm` by default. Set `SPX_BIN` to an absolute path to change
the installation directory. The installer copies the build toolchain's
`$(go env GOROOT)/lib/wasm/wasm_exec.js` to `.spx/bin/ispx/go.wasm.exec.js`.
`spx runweb` and all Web exports use this matched pair. Run `make build-wasm`
again after editing the interpreter or browser files. This leaves the installed
CLI and native library intact.

The interpreter reads `gox.mod` from the root of the supplied files, falling back to `gop.mod` only when `gox.mod` is
absent. It uses the last project that declares `.spx` as a project or work class. Without a matching declaration, it
uses the spx module's embedded `gox.mod`.

The Web runner includes the framework's classfiles and top-level `.xgo`, `.gop`, and `.gox` files. For example,
`Hero_actor.gox` uses the `*_actor.gox` declaration if present. Otherwise, XGo treats it as an ordinary classfile.

Update `game.js` and `ispx.wasm` together. Older runners omit the project metadata and custom classfiles. Hosts that used
`xgobuild.RegisterProject` must supply the complete declaration with the files passed to `initGame`, `ispx.Build`, or
`ispx.BuildFS`. For example, this `gox.mod` makes `words.TrimSpace` available in game scripts.

```text
project main.spx Game github.com/goplus/spx/v4 math
class -embed *.spx SpriteImpl
import words strings
```

The host can add this file in memory for each build. The interpreter does not resolve dependencies from `go.mod` or
download packages. It must already have bindings for the packages in the declaration.

The Web interpreter omits the ixgo bindings for `syscall/js` and `net/http` by default.
With `syscall/js`, a game can call browser APIs directly.
If the runner shares an origin with the page hosting it, someone else's game can read or modify that page and access data the site stores in the player's browser.
With `net/http`, a game can send requests that may carry the player's browser cookies, creating a cross-site request forgery (CSRF) risk.
Hosts embedding `pkg/ispx` can enable either import for project scripts by blank-importing its binding (`github.com/goplus/ixgo/pkg/syscall/js` or `github.com/goplus/ixgo/pkg/net/http`) in their WebAssembly entry point.

Run `bash .github/scripts/ci/test_go_coverage.sh web` to test the interpreter
and other Web packages under Node.js with `js/wasm`.

Run `make generate-runtime` to regenerate the interpreter registrations and private interface method data used by the
interpreter.
