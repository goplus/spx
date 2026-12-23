const assert = require('node:assert/strict')
const { readFileSync } = require('node:fs')
const path = require('node:path')
const test = require('node:test')
const vm = require('node:vm')

const server = readFileSync(path.join(__dirname, '../../spx/template/project/.godot/gdspx_web_server.py'), 'utf8')
const script = server.match(/<script>([\s\S]*?)<\/script>/)[1]

test('a watched export restarts only the playing tab, once the new engine is ready', async () => {
    const history = { state: { key: 'keep' }, replaceState(state) { this.state = state } }
    const status = { pid: 42, revision: 0 }
    let poll, ready, starts = 0, reloads = 0

    async function load() {
        const previous = starts
        const startGameBtn = { disabled: true, click() { starts++ } }
        const stopGameBtn = { disabled: true }
        const document = {
            body: { append() {} },
            createElement: () => ({ style: {} }),
            getElementById: id => ({ startGameBtn, stopGameBtn })[id],
        }
        vm.runInNewContext(script.replaceAll('%(pid)d', status.pid).replaceAll('%(revision)d', status.revision), {
            document, history,
            location: { reload() { reloads++ } },
            setTimeout(callback) { poll = callback },
            fetch: async () => ({ json: async () => status }),
            MutationObserver: class {
                constructor(callback) { this.callback = callback }
                observe(target) { assert.equal(target, startGameBtn); ready = this.callback }
                disconnect() { ready = null }
            },
        })
        await new Promise(setImmediate)
        assert.equal(starts, previous, 'started before initialization')
        startGameBtn.disabled = false
        ready?.()
        return stopGameBtn
    }

    await load()
    status.revision++
    await poll()
    assert.equal(reloads, 1)
    const stop = await load()
    assert.equal(starts, 0, 'an idle game started on save')
    stop.disabled = false
    status.revision++
    await poll()
    assert.equal(reloads, 2)
    await load()
    assert.equal(starts, 1)
    assert.ok(!ready)
    await load()
    assert.equal(starts, 1, 'a manual refresh consumed a stale restart')
    assert.equal(history.state.key, 'keep')
})
