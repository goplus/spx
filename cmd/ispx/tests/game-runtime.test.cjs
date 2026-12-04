const assert = require('node:assert/strict')
const { readFileSync } = require('node:fs')
const path = require('node:path')
const test = require('node:test')
const vm = require('node:vm')

const source = readFileSync(path.join(__dirname, '../web/game.js'), 'utf8')
const bindings = readFileSync(path.join(__dirname, '../../../godot_modules/spx/web/js/engine/gdspx.js'), 'utf8')

function newRunner(mode) {
    const calls = []
    const downloads = []
    const progress = []
    const exports = {}
    const goImports = {}
    const runtime = {
        _gdspx_ext_request_restart() { calls.push('restart') },
        _gdspx_audio_create_audio() {},
    }
    function checkBindings() {
        assert.equal(typeof context.gdspx_dispatch, 'function')
        assert.equal(typeof context.gdspx_audio_create_audio, 'function')
    }
    const context = {
        EnginePackMode: mode,
        LOG_LEVEL_VERBOSE: 1,
        isWasmCompressed: true,
        profiler: { profile: (_, fn) => fn(), mark() {}, measure() {} },
        GameGlobal: {},
        godotSdk: {
            set_engine(engine) {
                checkBindings()
                assert.equal(context.GameGlobal.engine, engine)
                calls.push('sdk')
            },
        },
        fetch: async url => {
            downloads.push(url)
            return { url, arrayBuffer: async () => url }
        },
        Engine: class {
            constructor(config) {
                calls.push('engine.create')
                assert.equal(config.wasmEngine, '/engine.wasm.br')
                this.rtenv = runtime
            }
            async init() {
                checkBindings()
                calls.push('engine.init')
            }
            async unpackEngineData(directory, name, data) {
                assert.equal(directory, 'engine')
                assert.equal(name, 'engine.zip')
                assert.equal(data, '/engine.zip')
                calls.push('engine.unpack')
            }
            async start({ args, canvas }) {
                assert.deepEqual(Array.from(args), ['--main-pack', 'engine/engine.zip', '--write-movie', 'engine/movie.avi'])
                assert.equal(canvas, runner.canvas)
                calls.push('engine.start')
            }
            updateAssetsData() {}
            deleteAssetsData() {}
        },
        Go: class {
            constructor() {
                checkBindings()
                this.importObject = goImports
            }
            run(instance) {
                assert.equal(instance.exports, exports)
                calls.push('logic.run')
                context.ispx_build = () => { calls.push('project.build') }
                return new Promise(() => {})
            }
        },
        WebAssembly: {
            Instance: class {},
            async instantiate(url, imports) {
                assert.equal(url, '/ispx.wasm.br')
                assert.equal(imports, goImports)
                calls.push('logic.load')
                return { instance: { exports } }
            },
            async instantiateStreaming(response, imports) {
                assert.equal((await response).url, '/ispx.wasm.br')
                assert.equal(imports, goImports)
                calls.push('logic.load')
                return { instance: { exports } }
            },
        },
        ispx_start(input) {
            assert.equal(input, null)
            assert.equal(context.Module, runtime)
            assert.equal(vm.runInContext('FFI === self', context), true)
            assert.equal(runner.gameLifecycle.completed, false)
            calls.push('project.start')
        },
        AllocGdObj: () => 1,
        ToJsObj: (_, result) => result,
        FreeGdObj() {},
    }
    context.window = context
    context.self = context
    vm.createContext(context)
    vm.runInContext(bindings, context)
    vm.runInContext(source, context)
    const runner = new context.GameRunner({
        gameCanvas: { focus: () => calls.push('focus') },
        recordingOnGameStart: true,
        onProgress: value => progress.push(value),
        assetURLs: {
            'engine.wasm': '/engine.wasm',
            'ispx.wasm': '/ispx.wasm',
            'engine.zip': '/engine.zip',
        },
    })
    return { runner, context, calls, downloads, progress }
}

test('forwards spx and XGo sources, JSON and root class framework files to the interpreter', () => {
    const { runner, context } = newRunner('normal')
    let inputs
    let candidates
    context.ispx_build = (files, other) => {
        inputs = files
        candidates = other
    }
    const source = { content: Buffer.from('func answer() int { return 42 }') }
    const metadata = { content: Buffer.from('project main.spx Game github.com/goplus/spx/v4 math\nclass -embed *.actor SpriteImpl\n') }
    const actor = { content: new TextEncoder().encode('onStart => {}').buffer }
    runner.buildGame({
        'helper.xgo': source, 'main.spx': { content: [] },
        'assets/index.json': { content: [] }, 'assets/hero.png': { content: [] },
        'gox.mod': metadata, 'gop.mod': metadata,
        'nested/gox.mod': metadata, 'go.mod': { content: [] },
        'Hero.actor': actor, 'nested/Hero.actor': actor,
    })
    assert.deepEqual(Object.keys(inputs).sort(), ['assets/index.json', 'gop.mod', 'gox.mod', 'helper.xgo', 'main.spx'])
    assert.deepEqual(Buffer.from(inputs['helper.xgo']), source.content)
    assert.deepEqual(Buffer.from(inputs['gox.mod']), metadata.content)
    assert.deepEqual(Object.keys(candidates).sort(), ['Hero.actor', 'go.mod'])
    assert.deepEqual(Buffer.from(candidates['Hero.actor']), Buffer.from(actor.content))
})

for (const [scenario, files, expected] of [
    ['with legacy metadata', ['gop.mod', 'Hero.actor'], ['Hero.actor']],
    ['without metadata', ['Info.gox', 'Other_tool.gox', 'helper.gop', 'Hero.actor'], ['Info.gox', 'Other_tool.gox', 'helper.gop']],
    ['without matching files', ['Hero.actor'], null],
    ['with metadata alone', ['gox.mod'], null],
]) {
    test(`selects root source candidates ${scenario}`, () => {
        const { runner, context } = newRunner('normal')
        let candidates
        context.ispx_build = (_, other) => { candidates = other }
        runner.buildGame(Object.fromEntries(['main.spx', ...files].map(name => [name, { content: [] }])))
        assert.deepEqual(candidates === null ? null : Object.keys(candidates), expected)
    })
}

for (const mode of ['normal', 'miniprogram', 'minigame']) {
    test(`preserves runtime bootstrap and project startup in ${mode} mode`, async () => {
        const { runner, context, calls, downloads, progress } = newRunner(mode)
        await runner.InitEngine()
        const prepare = mode === 'minigame' ? ['sdk'] : ['logic.load', 'logic.run']
        const initialize = mode === 'minigame' ? ['logic.load', 'logic.run'] : []
        assert.deepEqual(calls, [
            'engine.create', ...prepare, 'engine.init', 'engine.unpack', ...initialize, 'engine.start',
        ])
        const wasm = mode === 'minigame' ? [] : ['/engine.wasm.br', '/ispx.wasm.br']
        assert.deepEqual(downloads, [...wasm, '/engine.zip'])
        assert.deepEqual(progress, [0.5, 0.5, 0.6, 0.7, 0.8, 1])

        calls.length = 0
        await runner.InitGame({})
        await runner.StartGame()
        assert.deepEqual(calls, ['project.build', 'restart', 'project.start', 'focus'])
        const createAudio = context.gdspx_audio_create_audio
        assert.deepEqual({ ...createAudio() }, { low: 0, high: 0 })
    })
}

for (const mode of ['normal', 'minigame']) {
    test(`${mode} retries a failed Go launch before building the project`, async () => {
        const { runner, context, calls } = newRunner(mode)
        const run = context.Go.prototype.run
        const error = new Error('logic startup failed')
        context.Go.prototype.run = function () {
            context.Go.prototype.run = run
            if (mode === 'minigame') throw error
            return Promise.reject(error)
        }
        await assert.rejects(runner.InitEngine(), actual => actual === error)
        assert.equal(runner.engine, null)
        await runner.InitEngine()
        await runner.InitGame({})
        await runner.StartGame()
        assert.equal(calls.filter(call => call === 'logic.load').length, 2)
        assert.ok(calls.includes('project.start'))
    })
}

for (const step of ['init', 'unpackEngineData', 'start']) {
    test(`retries after engine.${step} fails without starting another Go runtime`, async () => {
        const { runner, context, calls } = newRunner('normal')
        const expected = new Error(step)
        const original = context.Engine.prototype[step]
        context.Engine.prototype[step] = function (...args) {
            context.Engine.prototype[step] = original
            throw expected
        }
        // A real Go runtime installs these callbacks, then stays alive across games.
        const run = context.Go.prototype.run
        const dispatch = () => {}
        context.Go.prototype.run = function (instance) {
            context.gdspx_dispatch = dispatch
            return run.call(this, instance)
        }
        await assert.rejects(runner.InitEngine(), err => err === expected)
        await runner.InitEngine()
        await runner.StartGame()
        assert.equal(calls.filter(call => call === 'logic.run').length, 1)
        assert.equal(calls.filter(call => call === 'engine.start').length, 1)
        assert.equal(context.gdspx_dispatch, dispatch)
    })
}

test('failed and exited engines cannot retire their successor', async () => {
    const { runner, context, calls } = newRunner('normal')
    const Base = context.Engine
    const engines = []
    context.Engine = class extends Base {
        constructor(config) {
            super(config)
            this.exit = config.onExit
            engines.push(this)
        }
        async start(args) {
            if (engines.length === 1) {
                this.exit(1)
                return
            }
            return super.start(args)
        }
    }
    await assert.rejects(runner.InitEngine(), /exited during startup/)
    await runner.InitEngine()
    engines[0].exit(1)
    assert.equal(runner.engine, engines[1])
    engines[1].exit(0)
    assert.equal(runner.engine, null)
    await runner.InitEngine()
    assert.equal(runner.engine, engines[2])
    assert.equal(calls.filter(call => call === 'logic.run').length, 1)
})
