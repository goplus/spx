const assert = require('node:assert/strict')
const { readFileSync } = require('node:fs')
const path = require('node:path')
const test = require('node:test')
const vm = require('node:vm')

const templates = path.join(__dirname, '../../spx/template/platform')
const source = file => readFileSync(path.join(templates, file), 'utf8')
const fflate = require('../../spx/template/platform/web/fflate.js')
const asScript = text => text.replace(/^import .*$/gm, '').replace(/export default (\w+);?/, 'globalThis.$1 = $1;')

for (const [mode, commonJS] of [['minigame', false], ['minigame', true], ['miniprogram', false]]) {
    test(`${mode}${commonJS ? ' CommonJS' : ''} retries startup on the same runner`, async () => {
        const canvas = { style: {} }
        const image = 'assets/sprites/龙🐲/costume-\\_.png'
        const project = fflate.zipSync({
            '.spx-archive/paths.json': fflate.strToU8(JSON.stringify({ version: 1, paths: [image] })),
            '.spx-archive/0': Uint8Array.of(12),
        })
        let attempts = 0
        let instances = 0
        let starts = 0
        let resets = 0
        const context = {
            canvas, GameGlobal: {}, GodotSDK: class {}, LOG_LEVEL_VERBOSE: 0,
            location: { hostname: 'localhost' }, console: { log() {}, error() {} },
            document: { getElementById: () => canvas, addEventListener() {} },
            addEventListener() {},
            fetch: async () => new Response(project),
            GameRunner: class {
                constructor(config) { this.config = config; instances++ }
                async InitEngine() {
                    if (++attempts === 1) throw new Error('pack unavailable')
                    this.engine = {}
                }
                async ResetGame() { context.gdspx_on_runtime_reset(0) }
                onRuntimeReset(code) { assert.equal(code, 0); resets++ }
                async InitGame(files) {
                    assert.deepEqual(Object.keys(files), [image])
                    assert.deepEqual([...new Uint8Array(files[image].content)], [12])
                }
                async StartGame() { starts++ }
            },
        }
        context.window = context
        context.self = context
        if (mode === 'minigame') {
            context.WXWebAssembly = WebAssembly
            vm.runInNewContext(asScript(source('webminigame/js/adpter.js')), context)
        } else {
            context.TextDecoder = TextDecoder
        }
        if (commonJS) {
            context.module = { exports: {} }
            context.exports = context.module.exports
        }
        vm.runInNewContext(source('web/fflate.js'), context)
        if (commonJS) {
            assert.equal(context.fflate, undefined)
            context.fflateModule = { default: context.module.exports }
        }
        vm.runInNewContext(source('web/project-archive.js'), context)
        let start
        if (mode === 'minigame') {
            vm.runInNewContext(asScript(source('webminigame/js/runner.js')), context)
            const runner = new context.MiniGameRunner()
            runner.onGameStart = async () => {}
            start = () => runner.startGame(() => {})
        } else {
            const script = Array.from(source('webminiprogram/index.html').matchAll(/<script>([\s\S]*?)<\/script>/g)).at(-1)[1]
            vm.runInNewContext(script, context)
            start = () => context.startGame({ dataUrl: 'game.zip' })
        }
        await assert.rejects(start(), /pack unavailable/)
        await start()
        assert.equal(instances, 1)
        assert.equal(starts, 1)
        await start()
        assert.equal(instances, 1)
        assert.equal(starts, 2)
        assert.equal(resets, 1)
    })
}

test('minigame retries render progress only until the loading screen is released', async () => {
    let attempts = 0
    let instances = 0
    const released = []
    const texture = Symbol('texture')
    const buffer = Symbol('buffer')
    const gl = new Proxy({
        createTexture: () => texture,
        createBuffer: () => buffer,
        bindTexture(_, value) {
            if (value !== null) assert.equal(value, texture)
        },
        deleteTexture: value => released.push(value),
        deleteBuffer: value => released.push(value),
        getShaderParameter: () => true,
        getProgramParameter: () => true,
    }, { get: (target, key) => target[key] ?? (() => {}) })
    const ctx = {
        scale() {}, fillRect() {}, fillText() {},
        drawImage(image) { assert.ok(image) },
    }
    const context = {
        wx: {
            getWindowInfo: () => ({ pixelRatio: 1 }),
            createImage: () => ({
                naturalWidth: 128, naturalHeight: 128,
                set src(_) { queueMicrotask(() => this.onload()) },
            }),
            loadSubpackage: ({ success }) => success(),
        },
        window: { innerWidth: 640, innerHeight: 480 },
        document: { createElement: () => ({ getContext: () => ctx }) },
        canvas: { getContext: () => gl },
        MiniGameRunner: class {
            constructor() { instances++ }
            async startGame(onProgress) {
                onProgress(0.5)
                if (++attempts === 1) throw new Error('pack unavailable')
                onProgress(1)
            }
        },
    }
    vm.runInNewContext(asScript(source('webminigame/js/loader.js')), context)
    const loader = new context.Loader()
    const first = loader.load()
    assert.equal(loader.load(), first)
    await assert.rejects(first, /pack unavailable/)
    assert.deepEqual(released, [])
    await loader.load()
    assert.deepEqual(released, [texture, buffer])
    await loader.load()
    assert.deepEqual(released, [texture, buffer])
    assert.equal(attempts, 3)
    assert.equal(instances, 1)
})
