// Decode transport aliases before handing the project to the same runner used
// by Builder. Only the in-memory project filesystem sees literal backslashes.
globalThis.unpackSpxProject = function (data) {
	const aliasDir = '.spx-archive'
	const { fflate } = globalThis
	if (!fflate || typeof fflate.unzipSync !== 'function') {
		throw new Error('fflate.unzipSync is unavailable')
	}

	// fflate stores entries in a plain object. Reject names that would mutate
	// its prototype or silently overwrite an earlier entry before extraction.
	const pendingZipNames = new Set()
	const zipEntries = fflate.unzipSync(new Uint8Array(data), {
		filter({ name }) {
			if (name === '__proto__' || name.includes('\\') || pendingZipNames.has(name)) {
				throw new Error(`Invalid or duplicate project ZIP entry: ${name}`)
			}
			pendingZipNames.add(name)
			return true
		},
	})

	const files = Object.create(null)
	const directories = new Set()
	const lastModified = Date.now()
	function addProjectEntry(name, bytes) {
		const directory = name.endsWith('/')
		const path = directory ? name.slice(0, -1) : name
		const parts = path.split('/')
		if (parts[0] === aliasDir || /^[a-zA-Z]:/.test(path) || path.includes('\0') ||
			parts.some(part => !part || part === '.' || part === '..')) {
			throw new Error(`Invalid project path: ${name}`)
		}
		// A file may not also be a directory, even across mapped entries.
		if (files[path] || (!directory && directories.has(path))) {
			throw new Error(`Conflicting project path: ${name}`)
		}
		for (let i = path.indexOf('/'); i >= 0; i = path.indexOf('/', i + 1)) {
			const parent = path.slice(0, i)
			if (files[parent]) throw new Error(`Conflicting project path: ${name}`)
			directories.add(parent)
		}
		if (directory) {
			directories.add(path)
			return
		}
		const content = bytes.byteOffset === 0 && bytes.byteLength === bytes.buffer.byteLength
			? bytes.buffer : bytes.slice().buffer
		files[path] = { lastModified, content }
	}

	// Consume each alias exactly once. Any unclaimed entry in the reserved
	// directory will fail the same path checks as an ordinary project file.
	const manifestPath = aliasDir + '/paths.json'
	if (pendingZipNames.delete(manifestPath)) {
		const manifest = JSON.parse(fflate.strFromU8(zipEntries[manifestPath]))
		if (!manifest || manifest.version !== 1 || !Array.isArray(manifest.paths)) {
			throw new Error('Invalid project path manifest')
		}
		for (const [index, path] of manifest.paths.entries()) {
			const alias = aliasDir + '/' + index
			if (!pendingZipNames.delete(alias) || typeof path !== 'string' || !path.startsWith('assets/') ||
				!path.includes('\\') || path.endsWith('/') || path.split(/[\\/]/).includes('..')) {
				throw new Error(`Invalid project path mapping at index ${index}`)
			}
			addProjectEntry(path, zipEntries[alias])
		}
	}

	for (const name of pendingZipNames) addProjectEntry(name, zipEntries[name])
	return files
}
