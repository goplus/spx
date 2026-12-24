const assert = require('node:assert/strict')
const { readFileSync } = require('node:fs')
const path = require('node:path')
const test = require('node:test')
const vm = require('node:vm')

const template = path.join(__dirname, '../../spx/template/platform/web')
const fflate = require(path.join(template, 'fflate.js'))
const context = vm.createContext({ fflate })
vm.runInContext(readFileSync(path.join(template, 'project-archive.js'), 'utf8'), context)
const unpack = context.unpackSpxProject

const data = Uint8Array.of(42)
const manifest = '.spx-archive/paths.json'
const alias = '.spx-archive/0'
const image = 'assets/sprites/TextEngine/costume-\\_.png'
const mapping = paths => fflate.strToU8(JSON.stringify({ version: 1, paths }))

test('unpacks POSIX project paths without URL decoding or exposing ZIP aliases', () => {
    const literal = image.replace('\\', '%5C')
    const other = 'assets/sprites/字\\符/index.json'
    const plain = { 'assets/': new Uint8Array(), [literal]: data }
    const files = unpack(fflate.zipSync({
        ...plain,
        [alias]: Uint8Array.of(1, 2),
        '.spx-archive/1': Uint8Array.of(3),
        [manifest]: mapping([image, other]),
    }))
    assert.equal(Object.getPrototypeOf(files), null)
    assert.deepEqual(Object.keys(files).sort(), [literal, image, other].sort())
    assert.deepEqual([...new Uint8Array(files[image].content)], [1, 2])
    assert.deepEqual([...new Uint8Array(files[other].content)], [3])
    assert.deepEqual([...new Uint8Array(files[literal].content)], [42])
    assert.ok(Number.isFinite(files[image].lastModified))
    assert.deepEqual(Object.keys(unpack(fflate.zipSync(plain))), [literal])
})

test('checks every restored path before passing files to the engine', () => {
    for (const name of [
        null, 'normal.png', 'assets/normal.png', '/assets/a\\b', 'src/a\\b', 'assets/a\\b/',
        'assets//a\\b', 'assets/./a\\b', 'assets/../a\\b', 'assets/..\\b', 'assets/a\\..\\b',
        'assets/a\\b\0x', 'C:/assets/a\\b',
    ]) {
        assert.throws(() => unpack(fflate.zipSync({ [manifest]: mapping([name]), [alias]: data })),
            /Invalid project path/, String(name))
    }
})

test('rejects incomplete, unknown and conflicting project mappings', () => {
    const paths = mapping([image])
    for (const entries of [
        { [manifest]: fflate.strToU8('null') },
        { [manifest]: mapping(null) },
        { [manifest]: fflate.strToU8('{"version":2,"paths":[]}') },
        { [manifest]: paths },
        { [alias]: data },
        { [manifest]: paths, '.spx-archive/00': data },
        { [manifest]: paths, [alias]: data, '.spx-archive/1': data },
        { [manifest]: mapping([image, image]), [alias]: data, '.spx-archive/1': data },
        { [manifest]: mapping([image, image + '/sub']), [alias]: data, '.spx-archive/1': data },
        { [manifest]: mapping([image + '/sub', image]), [alias]: data, '.spx-archive/1': data },
        { [manifest]: paths, [alias]: data, 'assets/sprites': data },
        { 'assets/': new Uint8Array(), assets: data },
        { assets: data, 'assets/sprite': data },
        { 'assets/sprite': data, assets: data },
    ]) {
        assert.throws(() => unpack(fflate.zipSync(entries)), /project path/)
    }
})

test('rejects unsafe and duplicate ZIP entries before fflate can merge them', () => {
    for (const name of ['a\\b', '../escape', '/abs', 'C:/absolute', 'a//b', 'a\0b', '.spx-archive']) {
        assert.throws(() => unpack(fflate.zipSync({ [name]: data })), /project/)
    }
    // Construct central-directory names that fflate.zipSync cannot represent
    // in a plain JS object, keeping the byte lengths unchanged.
    for (const name of ['__proto__', 'duplicate']) {
        const zipped = Buffer.from(fflate.zipSync({ duplicate: data, temporary: data }))
        zipped.write(name, zipped.lastIndexOf('temporary'))
        assert.throws(() => unpack(zipped), /Invalid or duplicate project ZIP entry/)
    }
})

test('the web lab reads capture metadata and initializes the runner with restored paths', async () => {
    const project = fflate.zipSync({
        'assets/index.json': fflate.strToU8('{"name":"TextEngine"}'),
        [manifest]: mapping([image]),
        [alias]: data,
    })
    let mounted
    const runner = { initGame(files) { mounted = files }, startGame() {} }
    const page = vm.createContext({
        document: { getElementById: () => ({ contentWindow: runner, style: {}, addEventListener() {}, setAttribute() {} }) },
        location: { search: '' }, addEventListener() {}, URLSearchParams, TextDecoder,
        fetch: async () => new Response(project), unpackSpxProject: unpack,
    })
    page.window = page
    vm.runInContext(readFileSync(path.join(template, 'lab/index.js'), 'utf8'), page)
    const files = await page.loadProjectArchive('/game.zip')
    assert.equal(page.parseCaptureProject(files).projectKey, 'TextEngine')
    await page.startProjectSession(files)
    assert.deepEqual(Object.keys(mounted).sort(), ['assets/index.json', image])
})
