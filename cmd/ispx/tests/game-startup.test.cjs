const assert = require('node:assert/strict')
const { readFileSync } = require('node:fs')
const path = require('node:path')
const test = require('node:test')
const vm = require('node:vm')

const source = readFileSync(path.join(__dirname, '../web/game.js'), 'utf8')

function deferred() {
    let resolve
    let reject
    const promise = new Promise((res, rej) => {
        resolve = res
        reject = rej
    })
    return { promise, resolve, reject }
}

function newRunner(fetch, calls, overrides) {
    const context = {
        fetch,
        EnginePackMode: 'normal',
        LOG_LEVEL_VERBOSE: 1,
        isWasmCompressed: false,
        profiler: { profile: (_, fn) => fn() },
        WorkerMessageManager: class {},
        GdspxFuncs: class {},
        Engine: class {
            async init() { calls.push('init') }
            async unpackEngineData(_, __, data) {
                calls.push('unpack')
                assert.equal(data, 'pack bytes')
            }
            async start() { calls.push('start') }
        },
        ...overrides,
    }
    context.window = context
    context.self = context
    vm.runInNewContext(source, context)
    const runner = new context.GameRunner({
        assetURLs: {
            'engine.wasm': '/engine.wasm',
            'ispx.wasm': '/ispx.wasm',
            'engine.zip': '/engine.zip',
        },
    })
    runner.startLogicWasm = async response => {
        calls.push('logic')
        assert.equal((await response).url, '/ispx.wasm')
    }
    return runner
}

function startRunner(queued = false) {
    const engine = deferred()
    const pack = deferred()
    const calls = []
    const runner = newRunner(url => {
        calls.push(url)
        if (url === '/engine.wasm') return engine.promise
        if (url === '/engine.zip') return Promise.resolve({ arrayBuffer: () => pack.promise })
        return Promise.resolve({ url })
    }, calls)
    return { engine, pack, calls, runner, started: queued ? runner.InitEngine() : runner.initEngine() }
}

test('starts all downloads before engine initialization and waits for the pack', async () => {
    const { engine, pack, calls, started } = startRunner()
    assert.deepEqual(calls, ['/engine.wasm', '/ispx.wasm', '/engine.zip'])
    engine.resolve({ arrayBuffer: async () => 'engine bytes' })
    await new Promise(setImmediate)
    assert.deepEqual(calls.slice(3), ['logic', 'init'])
    pack.resolve('pack bytes')
    await started
    assert.deepEqual(calls.slice(3), ['logic', 'init', 'unpack', 'start'])
})

test('reports an early pack download failure when unpacking', async () => {
    const { engine, pack, started } = startRunner()
    pack.reject(new Error('pack failed'))
    await new Promise(setImmediate)
    engine.resolve({ arrayBuffer: async () => 'engine bytes' })
    await assert.rejects(started, /pack failed/)
})

test('skips downloads for a stopped or running runner', async () => {
    const calls = []
    const runner = newRunner(url => calls.push(url), [])
    runner.pendingStops = 1
    await runner.initEngine()
    runner.pendingStops = 0
    runner.engine = {}
    await runner.initEngine()
    assert.deepEqual(calls, [])
})

for (const stop of ['StopGame', 'ResetGame']) {
    test(`does not initialize after ${stop} during engine download`, async () => {
        const { engine, pack, calls, runner, started } = startRunner(true)
        await new Promise(setImmediate)
        assert.deepEqual(calls, ['/engine.wasm', '/ispx.wasm', '/engine.zip'])

        const stopped = runner[stop]()
        pack.resolve('pack bytes')
        engine.resolve({ arrayBuffer: async () => 'engine bytes' })
        await Promise.all([started, stopped])

        assert.deepEqual(calls, ['/engine.wasm', '/ispx.wasm', '/engine.zip'])
        assert.equal(runner.engine, null)
        assert.equal(runner.pendingStops, 0)
    })
}

test('retries engine initialization after failed downloads skip queued stops', async () => {
    const engine = deferred()
    const calls = []
    let attempts = 0
    const runner = newRunner(url => {
        calls.push(url)
        if (url === '/engine.wasm') {
            return ++attempts === 1 ? engine.promise
                : Promise.resolve({ arrayBuffer: async () => 'engine bytes' })
        }
        if (url === '/engine.zip') return Promise.resolve({ arrayBuffer: async () => 'pack bytes' })
        return Promise.resolve({ url })
    }, calls)
    const started = runner.InitEngine()
    await new Promise(setImmediate)
    const stopped = runner.StopGame()
    const reset = runner.ResetGame()
    const settled = Promise.allSettled([started, stopped, reset])
    const error = new Error('engine download failed')
    engine.reject(error)

    assert.deepEqual(await settled, Array(3).fill({ status: 'rejected', reason: error }))
    assert.equal(runner.pendingStops, 0)
    await runner.InitEngine()
    assert.equal(attempts, 2)
    assert.deepEqual(calls.slice(3), [
        '/engine.wasm', '/ispx.wasm', '/engine.zip', 'logic', 'init', 'unpack', 'start',
    ])
})

test('runner page retries failed initialization and resets a ready engine', async () => {
    const html = readFileSync(path.join(__dirname, '../web/runner.html'), 'utf8')
    const script = Array.from(html.matchAll(/<script>([\s\S]*?)<\/script>/g)).at(-1)[1]
    let attempts = 0
    let resets = 0
    const error = new Error('pack download failed')
    const context = {
        EnginePackMode: 'normal',
        LOG_LEVEL_NONE: 0,
        document: { getElementById: () => ({}) },
        addEventListener() {},
        dispatchEvent() {},
        Event,
        createCaptureBridge: () => ({}),
        GameRunner: class {
            async InitEngine() {
                if (++attempts === 1) throw error
                this.engine = {}
            }
            async ResetGame() { resets++ }
        },
    }
    context.window = context
    vm.runInNewContext(script, context)
    await assert.rejects(context.initEngine(), err => err === error)
    await context.initEngine()
    await context.initEngine()
    assert.equal(attempts, 2)
    assert.equal(resets, 1)
})

function loadEngine(overrides) {
    const dir = path.join(__dirname, '../../../godot_modules/spx/web/js/engine')
    const context = { Features: {}, Preloader: class { setProgressFunc() {} }, ...overrides }
    context.window = context
    for (const file of ['config.js', 'engine.js']) {
        vm.runInNewContext(readFileSync(path.join(dir, file), 'utf8'), context)
    }
    return context
}

test('Godot initialization is shared only by calls on the same engine', async () => {
    const loading = deferred()
    const context = loadEngine({ Godot: () => loading.promise })
    const first = new context.Engine()
    const second = new context.Engine()
    const expected = new Error('wasm module failed')
    const started = first.init()
    const joined = first.init()
    assert.equal(started, joined)
    assert.equal(first.rtenv, null)
    loading.reject(expected)
    await assert.rejects(started, err => err === expected)
    const fsFailure = new Error('file system startup failed')
    let releases = 0
    context.Godot = async () => ({
        initFS: async () => { throw fsFailure },
        getPThread: () => null,
        onExit: () => { releases++ },
    })
    await assert.rejects(first.init(), err => err === fsFailure)
    assert.equal(releases, 1)
    assert.equal(context.Module, null)
    context.Godot = async () => ({ initFS: async () => {} })
    await first.init()
    await second.init()
    assert.ok(first.rtenv)
    assert.ok(second.rtenv)
    assert.notEqual(first.rtenv, second.rtenv)
})

test('each failed pack download shuts down its worker pool before module exit', async () => {
    const cleanup = []
    const context = loadEngine({
        Godot: async () => ({
            async initFS() {},
            getPThread: () => ({ terminateAllThreads() { cleanup.push('workers') } }),
            onExit: code => cleanup.push(code),
        }),
    })
    const runner = newRunner(async url => new Response('', {
        status: url === '/engine.zip' ? 503 : 200,
    }), [], { EnginePackMode: 'worker', Engine: context.Engine })

    for (let attempt = 0; attempt < 2; attempt++) {
        await assert.rejects(runner.InitEngine(), /engine\.zip.*503/)
        assert.equal(context.Module, null)
    }
    assert.deepEqual(cleanup, ['workers', 1, 'workers', 1])
})

test('a failed instantiateWasm hook releases workers created before Godot resolves', async () => {
    const error = new Error('invalid engine.wasm')
    let shutdowns = 0
    const context = loadEngine({
        WebAssembly: { instantiate: async () => { throw error } },
        Godot: config => new Promise(resolve => {
            config.getPThread = () => ({ terminateAllThreads() { shutdowns++ } })
            config.instantiateWasm({}, resolve)
        }),
    })
    const engine = new context.Engine()
    await assert.rejects(engine.init(), err => err === error)
    assert.equal(shutdowns, 1)
    assert.equal(engine.rtenv, null)
})

test('an HTTP error body is rejected before retrying the pack download', async () => {
    let downloads = 0
    const calls = []
    const runner = newRunner(async url => {
        if (url === '/engine.zip' && ++downloads === 1) {
            return new Response('Not Found', { status: 404 })
        }
        return { url, arrayBuffer: async () => url === '/engine.zip' ? 'pack bytes' : 'engine bytes' }
    }, calls)
    await assert.rejects(runner.InitEngine(), /engine\.zip.*404/)
    await runner.InitEngine()
    assert.equal(downloads, 2)
    assert.equal(calls.filter(call => call === 'start').length, 1)
})

test('Engine.load retries rejected downloads and preserves a newer pending load', async () => {
    const pending = []
    const context = loadEngine({
        requestAnimationFrame() {},
        Preloader: class {
            loadPromise() {
                const download = deferred()
                pending.push(download)
                return download.promise
            }
        },
    })
    const first = context.Engine.load('a')
    pending[0].reject(new Error('offline'))
    await assert.rejects(first, /offline/)
    const second = context.Engine.load('b')
    assert.equal(pending.length, 2)
    context.Engine.unload()
    const third = context.Engine.load('c')
    pending[1].reject(new Error('old load failed'))
    await assert.rejects(second, /old load failed/)
    assert.equal(context.Engine.load('c'), third)
    pending[2].resolve('wasm')
    assert.equal(await third, 'wasm')
})

test('a failed extension load rejects start before Godot runs main', async () => {
    const library = deferred()
    const loaded = []
    let mainCalls = 0
    const context = loadEngine({
        HTMLCanvasElement: class {},
        Godot: async () => ({
            async initFS() {},
            initConfig() {},
            setRecorderCanvas() {},
            loadDynamicLibrary(name) { loaded.push(name); return library.promise },
            callMain() { mainCalls++ },
        }),
    })
    const engine = new context.Engine({
        canvas: new context.HTMLCanvasElement(),
        locale: 'en',
        gdextensionLibs: ['gdspx.wasm', 'extension.wasm'],
    })
    const starting = engine.start()
    await new Promise(setImmediate)
    assert.deepEqual(loaded, ['extension.wasm'])
    assert.equal(mainCalls, 0)
    library.reject(new Error('extension download failed'))
    await assert.rejects(starting, /extension download failed/)
})
