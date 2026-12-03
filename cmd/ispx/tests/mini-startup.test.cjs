const assert = require('node:assert/strict')
const { readFileSync } = require('node:fs')
const path = require('node:path')
const test = require('node:test')
const vm = require('node:vm')

const templates = path.join(__dirname, '../../spx/template/platform')
const source = file => readFileSync(path.join(templates, file), 'utf8')
const asScript = text => text.replace(/^import .*$/gm, '').replace(/export default (\w+);/, 'globalThis.$1 = $1;')

for (const mode of ['minigame', 'miniprogram']) {
    test(`${mode} retries startup on the same runner`, async () => {
        const canvas = { style: {} }
        let attempts = 0
        let instances = 0
        let starts = 0
        let resets = 0
        const context = {
            canvas, GameGlobal: {}, GodotSDK: class {}, LOG_LEVEL_VERBOSE: 0,
            location: { hostname: 'localhost' }, console: { log() {}, error() {} },
            document: { getElementById: () => canvas, addEventListener() {} },
            addEventListener() {}, fflate: { unzipSync: () => ({}) },
            fetch: async () => new Response('project'),
            GameRunner: class {
                constructor(config) { this.config = config; instances++ }
                async InitEngine() {
                    if (++attempts === 1) throw new Error('pack unavailable')
                    this.engine = {}
                }
                async ResetGame() { context.gdspx_on_runtime_reset(0) }
                onRuntimeReset(code) { assert.equal(code, 0); resets++ }
                async InitGame() {}
                async StartGame() { starts++ }
            },
        }
        context.window = context
        context.self = context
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

test('minigame loader can initialize its GL texture and retry project startup', async () => {
    let attempts = 0
    let instances = 0
    let textureBound = false
    const texture = {}
    const gl = new Proxy({
        createTexture: () => texture,
        bindTexture: (_, value) => { assert.equal(value, texture); textureBound = true },
        getShaderParameter: () => true,
        getProgramParameter: () => true,
    }, { get: (target, key) => target[key] ?? (() => {}) })
    const context = {
        wx: {
            getWindowInfo: () => ({ pixelRatio: 1 }),
            createImage: () => ({ set src(_) { queueMicrotask(() => this.onload()) } }),
            loadSubpackage: ({ success }) => success(),
        },
        window: {}, document: { createElement: () => ({ getContext: () => ({ scale() {} }) }) },
        canvas: { getContext: () => gl },
        MiniGameRunner: class {
            constructor() { instances++ }
            async startGame() { if (++attempts === 1) throw new Error('pack unavailable') }
        },
    }
    vm.runInNewContext(asScript(source('webminigame/js/loader.js')), context)
    const loader = new context.Loader()
    loader.onProgress = () => {}
    assert.ok(textureBound)
    const first = loader.load()
    assert.equal(loader.load(), first)
    await assert.rejects(first, /pack unavailable/)
    await loader.load()
    assert.equal(attempts, 2)
    assert.equal(instances, 1)
})
