const assert = require('node:assert/strict')
const { readFileSync } = require('node:fs')
const path = require('node:path')
const test = require('node:test')
const vm = require('node:vm')

const source = readFileSync(path.join(__dirname, '../../spx/template/platform/web/lab/index.js'), 'utf8')

function directory(name, entries = []) {
    return {
        kind: 'directory', name,
        values: () => entries.values(),
        async getDirectoryHandle(key) {
            const entry = entries.find(item => item.name === key)
            if (!entry) throw Object.assign(new Error(key), { name: 'NotFoundError' })
            return entry
        },
        async getFileHandle(key) {
            throw Object.assign(new Error(key), { name: 'NotFoundError' })
        },
    }
}

function runFolder(name, onRead = () => {}) {
    const png = {
        kind: 'file', name: name + '.png',
        async getFile() {
            await onRead()
            return { name: this.name, size: 4, lastModified: 0 }
        },
    }
    return directory('root', [directory('spx-snapshots', [
        directory('demo', [directory('runs', [directory(name, [png])])]),
    ])])
}

function lab() {
    const urls = new Map()
    let nextURL = 0
    let timer
    const nodes = new Map()
    const element = () => ({ style: {}, addEventListener() {}, setAttribute() {}, appendChild() {} })
    const context = vm.createContext({
        document: {
            createElement: element,
            getElementById(id) {
                if (!nodes.has(id)) nodes.set(id, element())
                return nodes.get(id)
            },
        },
        location: { search: '' }, addEventListener() {}, URLSearchParams,
        setTimeout(callback) { timer = callback; return 1 },
        clearTimeout() { timer = null },
        URL: {
            createObjectURL(file) {
                const url = 'blob:' + ++nextURL
                urls.set(url, file.name)
                return url
            },
            revokeObjectURL(url) { urls.delete(url) },
        },
    })
    context.window = context
    vm.runInContext(source, context)
    const state = vm.runInContext('captureState', context)
    state.project = { projectKey: 'demo' }
    return {
        state, urls, context, refresh: context.refreshCaptureCompare,
        schedule: context.scheduleCaptureCompareRefresh, runTimer: () => timer(),
        summary: () => nodes.get('captureCompareSummary').textContent,
    }
}

async function pauseRefresh(page, name) {
    const entered = Promise.withResolvers()
    const fileRead = Promise.withResolvers()
    page.state.rootHandle = runFolder(name, () => {
        entered.resolve()
        return fileRead.promise
    })
    const done = page.refresh()
    await entered.promise
    return { done, resolve: fileRead.resolve, reject: fileRead.reject }
}

test('a failed frame keeps other comparisons and releases every decoded bitmap', async () => {
    const { context } = lab()
    const open = new Set()
    context.createImageBitmap = async file => {
        if (file.decodeError) throw new Error('invalid PNG')
        open.add(file)
        return { width: 1, height: 1, file, close: () => assert.ok(open.delete(file), 'bitmap closed twice') }
    }
    context.readCaptureGrayscalePixels = bitmap => {
        if (bitmap.file.pixelError) throw new Error('unreadable canvas')
        return [0]
    }
    const names = ['healthy', 'bad baseline', 'bad run', 'bad pixels']
    const baseline = new Map()
    const run = new Map()
    for (const name of names) {
        baseline.set(name, { decodeError: name === 'bad baseline' })
        run.set(name, { decodeError: name === 'bad run', pixelError: name === 'bad pixels' })
    }

    const rows = await context.buildCaptureComparisons(baseline, run)
    const results = new Map(rows.map(row => [row.name, row.similarity]))
    assert.equal(results.get('healthy').score, 1)
    for (const name of ['bad baseline', 'bad run', 'bad pixels']) {
        const result = results.get(name)
        assert.equal(result.status, 'error')
        assert.equal(result.detail, name === 'bad pixels' ? 'unreadable canvas' : 'invalid PNG')
        assert.equal(result.score, null)
    }
    assert.equal(open.size, 0, 'all decoded bitmaps released')
})

test('capture refresh keeps the displayed preview usable until its replacement is ready', async () => {
    const page = lab()
    page.state.rootHandle = runFolder('first')
    await page.refresh()
    assert.deepEqual([...page.urls.values()], ['first.png'])

    const pending = await pauseRefresh(page, 'second')
    assert.match(page.summary(), /run first/)
    assert.deepEqual([...page.urls.values()], ['first.png'])
    pending.resolve()
    await pending.done
    assert.match(page.summary(), /run second/)
    assert.deepEqual([...page.urls.values()], ['second.png'])
})

test('scheduling a new folder invalidates pending reads during the debounce delay', async () => {
    const page = lab()
    page.state.rootHandle = runFolder('first')
    await page.refresh()
    const pending = await pauseRefresh(page, 'slow')
    page.state.rootHandle = runFolder('latest')
    page.schedule()
    pending.resolve()
    await pending.done
    assert.match(page.summary(), /run first/)
    assert.deepEqual([...page.urls.values()], ['first.png'])
    await page.runTimer()
    assert.match(page.summary(), /run latest/)
})

for (const outcome of ['success', 'error']) {
    test(`an older refresh ending in ${outcome} cannot replace the latest folder's preview`, async () => {
        const page = lab()
        const pending = await pauseRefresh(page, 'slow')
        page.state.rootHandle = runFolder('latest')
        await page.refresh()
        if (outcome === 'success') pending.resolve()
        else pending.reject(new Error('folder unavailable'))
        await pending.done
        assert.match(page.summary(), /run latest/)
        assert.deepEqual([...page.urls.values()], ['latest.png'])
    })
}
