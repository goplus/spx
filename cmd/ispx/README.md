# Web interpreter development

The browser assets and JavaScript tests are under `cmd/ispx/web` and `cmd/ispx/tests`.

From the repository root, run `make build-wasm` to build `cmd/ispx/ispx.wasm` and refresh the installed Web interpreter
used by `spx runweb`.

The Web interpreter omits the ixgo bindings for `syscall/js` and `net/http` by default.
With `syscall/js`, a game can call browser APIs directly.
If the runner shares an origin with the page hosting it, someone else's game can read or modify that page and access data the site stores in the player's browser.
With `net/http`, a game can send requests that may carry the player's browser cookies, creating a cross-site request forgery (CSRF) risk.
Hosts embedding `pkg/ispx` can enable either import for project scripts by blank-importing its binding (`github.com/goplus/ixgo/pkg/syscall/js` or `github.com/goplus/ixgo/pkg/net/http`) in their WebAssembly entry point.

Run `python3 cmd/ispx/build_test.py` to test the build script with a stub Go command. CI runs the Web interpreter's Go
tests under Node.js with `js/wasm`.

Run `make generate-runtime` to regenerate the interpreter registrations and private interface method data used by the
interpreter.
