## Architecture

### 0. Overall architecture

SPX consists of the XGo game runtime, platform bindings, and the SPX fork of Godot. Game logic is written in XGo/SPX, while rendering, audio, input, physics, and platform integration are provided by the engine.

The Go-to-engine boundary differs by platform. Native platforms use GDExtension/native bindings. Web builds combine Go WASM with an Emscripten-built Godot runtime and JavaScript bridge code.

Unhandled coroutine panics reach the engine as `coroutine.PanicReport`, preserving the original value, thread name, and stack at the fault. The engine includes this context in its log and `OnRuntimePanic` callback. `ErrAbortThread` and `ErrStopThisScript` remain normal control flow and are not reported. Shutdown barriers wait for panic reporting to finish, and lifecycle cleanup still runs if the reporter panics.

### Responsibilities and dependency direction

| Layer | Responsibility | Boundary |
| --- | --- | --- |
| Root `spx` package | Public game/sprite API, resource assembly, costume frames, animation payloads, sound playback lifecycle, script and frame orchestration | Owns live game objects and engine proxies |
| `internal/core/clock` | Logical frame time, fixed steps and timers | Backend-independent game clock; distinct from wall time |
| `internal/core/collision` | Collider types, precision defaults and AABB rules | Domain rules without engine dependencies |
| `internal/core/scratch` | Scratch values, lists, operators and pen semantics | Isolated compatibility rules without engine dependencies |
| `internal/core/project` | Configuration, shared asset index parsing and merging, packed overlays, fonts and display plans | Consumes resource capabilities; does not select an engine |
| `internal/core/tilemap` | Tilemap parsing, data models and map bounds | Separate package without engine dependencies |
| `internal/core/runtime`, `internal/core/input` | Input normalization, replay values and script-loop rules | Operates on values and supplied callbacks/clocks |
| `internal/base` | Default values and reusable slice operations | Depends only on the standard library |
| `internal/base/fileutil` | File operations, portable path checks, stable reads and ZIP preflight checks | Separate APIs preserve the guarantees of each operation |
| Other `internal/base/*` packages | Numeric conversions, JSON validation, HTTP policy and source tooling | Independent utility packages without engine dependencies |
| `internal/engine` | Engine lifecycle, coordinate adaptation and frame synchronization | Uses typed manager wrappers |
| `internal/engine/coroutine` | Cooperative scheduling, waits, script lifetime and shutdown barriers | Separate package; coordinates engine-thread calls through `internal/engine/platform` |
| `internal/engine/ui` | UI controls, text layout and UI node binding | Separate package with a one-way dependency on `internal/engine` |
| `internal/engine/wrap` | Manager wrappers, main-thread dispatch and binding state | Public and internal calls share wrappers that privately hold raw backends |
| `internal/gdengine` | Native/Web transport, callbacks and binding lifecycle | Backends only convert arguments and implement ABI calls |
| `godot_modules/spx` | Engine-side implementation and exported manager declarations | Owned by SPX; built with the separate Godot checkout |
| CLI path and project preparation | Resolve source/generated directories and prepare project inputs | Explicit command directories and returned preparation errors |

```mermaid
flowchart TD
    API[spx composition and gameplay] --> Core[core project and runtime]
    API --> Engine[engine]
    Core --> Input[core/input values and policies]
    Engine --> Input
    Engine --> Wrappers[engine/wrap and gdengine]
    Wrappers --> Godot[godot_modules/spx]
    CLI[CLI packaging] --> Core
```

Configuration parsing receives a resource directory once. The root package's `resources.go` places engine lookup **below** the packed configuration overlay, so later sprite, sound and tilemap reads use the same directory and precedence rules. Preparation resolves assets from that directory without consulting the previous game's global asset root. Font discovery and binary availability are optional directory capabilities: a Web interpreter can verify a font mounted in Godot without reading its binary through the interpreter filesystem. Neither core parsing nor offline packaging should need a running engine or a global backend registration hook.

Input events belong to `internal/core/input`; `internal/engine` keeps aliases for its callers. This avoids conversion copies and lets input policy tests run without engine initialization. The public named key-code API remains compatible.

The root package is intentionally the composition layer. Public overloads, reflection-based XGo objects and generated interpreter exports constrain package boundaries. Move reusable policy into core packages; keep an engine-bound, single-consumer implementation beside its owner. A file split alone does not create a useful architectural boundary.

### Manager binding lifetime

Shared manager wrappers capture one binding before dispatch and recheck that same binding when the queued call executes. Rebinding cannot redirect an old call to a new session. Binding lookup, installation, dispatcher snapshots and native platform probes share `platform.ManagerMu` in short critical sections; no lock crosses dispatch or backend callbacks.

Release rejects later lookups and queued calls but does not wait for calls that passed their final target check. The engine lifecycle still owns coroutine draining and backend resource destruction. Direct reads or writes of public manager globals require coordination with link/unlink; retained wrappers and zero-value facades use the synchronized lookup path.

### Preparation and effects

Binding generation prepares headers and parses the source ABI in memory, renders and formats all targets into one output plan, then publishes the plan. It does not use the checked-in ABI header as temporary storage. Rendering or validation failure leaves published output unchanged. Publication is not a multi-file filesystem transaction: an I/O failure during commit can still leave a partially written set. See [code generation](./code_generator.md).

CLI path resolution does not change process cwd. Commands receive their source or generated-project directory explicitly. Project preparation returns errors to command orchestration and cleans up temporary source after dependency resolution. Tests and command paths can reuse preparation without changing the caller's cwd. Legacy execution helpers still contain `Fatalf`, and command dispatch still sets `GODEBUG`; those broader process effects have not been migrated.

### Project load plan

After opening resources and parsing command-line flags, `game_load.go` coordinates a `projectPlan`. `game_prepare.go` prepares the plan and its stage entries; `game_apply.go` applies them. Preparation processes project constraints, sprite fields, tilemap, and stage entries in that order. Each stage entry immediately prepares its required prototype so a later syntax error cannot hide an earlier configuration read error. Application reuses the Go parsing results without rereading sprite and stage configurations.

Preparation resolves system settings once and stores them in the plan. Omitted or empty `layerSortMode` and `"none"` preserve manual ordering. `"vertical"` enables automatic sorting. Any other value fails preparation before the engine applies project settings.

Field preparation allocates pointers and interfaces only on a temporary game value. Stage plans retain direct field indices and property values, then bind the corresponding live fields during application without repeating name lookup. A failure during plan preparation publishes no sprite fields, prototypes or shapes, applies no fonts and allocates no engine objects. Empty groups do not read prototypes; failed monitor bindings are skipped, and BGM or optional decorator failures remain nonfatal.

After applying fonts, the game installs the prepared tilemap before changing runtime and physics settings or binding sprite proxies. It then configures the display and camera, applies map contents and audio, creates stage instances and queues bootstrap work. Background music loads on demand.

For directory tilemaps, Go first checks that `tilemap.json` contains a nonempty object. Godot rereads the file through `ReplaceTilemap` and retires the old layers only after all new layers attach, even for a same-name reload. Go then clears the old decorators and updates the active map. A read, parse or attachment failure preserves the previous map. This guarantee does not extend to other project setup steps.

Native and Web runtimes resolve the `ReplaceTilemap` binding at startup, even for projects without tilemaps. Rebuild the runtime together with the Go bindings.

### Runtime assets and sprite layouts

CLI and `launchpack` share the `RuntimeNames` naming contract and complete-set `Assets.ValidateFiles` checks. Interpreted execution selects Engine, adjacent PCK and bridge for the actual host. The CLI uses embedded assets when available. Otherwise it requires a complete runtime in the directory of the resolved executable or the absolute directory selected by `SPX_BIN`. Source mode may build its bridge in a separate directory; published and explicit-manifest acquisition retain their version, hash and use-lease checks.

The selected directory must contain the Engine and PCK for the requested version and the bridge for the host platform. Missing files, symbolic links or mismatched names fail validation immediately. The CLI never searches another installation for replacements. A bridge without version metadata can only be checked by file name and location.

`spriteTypeInfo` records each type's first direct SpriteImpl field, generated owner slot, `InitFrom` calls and user fields. Clone hook signatures are checked only for actual cloning or nonempty stage groups, so they do not constrain sprites that are never cloned. Loading validates the owner before zeroing storage; lookup and cloning share the layout. Handwritten sprites may move the direct base field, while existing shallow-reference and List `InitFrom` behavior is preserved. `core/project.WritableField` centralizes access to unexported generated fields without changing public SPX APIs or interpreter-visible signatures.

### Verification boundaries

Dependency checks for `./internal/core/project` and `./cmd/spx/internal/pack` must exclude `internal/engine` and `internal/gdengine`, keeping core parsing and offline packaging independent of the engine backend.

Test core rules and engine adapters separately. Run the root and interpreter suites, and test the nested `internal/cmd/codegen` module independently. Changes to ABI declarations or engine-side behavior also require building the affected native/Web targets.

### 1. PC platforms

Desktop builds support two primary workflows:

- interpreted development through `spx run`;
- native runtime execution through `spx runnative`, editor execution, or exported desktop packages.

SPX communicates with Godot through generated native bindings. Runtime assets and the matching engine binary must be installed before native execution.

### 2. Web platform

Web builds contain a Go WASM module, a Godot Web export, and JavaScript glue. SPX supports `normal`, `minigame`, and `miniprogram` modes. The same mode must be used while preparing, building, and exporting assets.

Normal mode runs the host integration on the browser main thread. Mini-game and mini-program modes add platform-specific adapters.

### 3. Android platform

Android exports use the Godot Android template together with the SPX runtime and generated bindings. Building from source requires the Android SDK, NDK, JDK, and the SPX Godot fork.

### 4. iOS platform

iOS exports use the Godot iOS template and SPX runtime. Local exports require the Apple toolchain and signing configuration. The build orchestration prepares the required engine artifacts before the project export step.
