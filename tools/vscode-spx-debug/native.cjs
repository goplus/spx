// SPDX-License-Identifier: Apache-2.0

const fs = require('node:fs');
const path = require('node:path');
const vscode = require('vscode');

function registerGoHostDebugger(context, scriptSession) {
    context.subscriptions.push(vscode.debug.registerDebugAdapterTrackerFactory('spx', {
        createDebugAdapterTracker(session) { return trackScript(scriptSession(session)); }
    }));
    context.subscriptions.push(vscode.debug.registerDebugAdapterDescriptorFactory('spx-native', {
        createDebugAdapterDescriptor(session) {
            const engine = session.parentSession && availableEngine(scriptSession(session.parentSession));
            const host = engine?.host;
            if (!host || host.session || engine.pid !== session.configuration.pid) {
                throw new Error('Run SPX: Attach to Go Host for the current engine.');
            }
            host.session = session;
            return host.descriptor;
        }
    }));
    context.subscriptions.push(vscode.debug.onDidTerminateDebugSession(session => {
        if (session.type === 'spx') {
            setEngine(scriptSession(session));
        } else if (session.type === 'spx-native' && session.parentSession) {
            const { engine } = scriptSession(session.parentSession);
            if (engine?.host?.session?.id === session.id) {
                engine.host.session = undefined;
                engine.host = undefined;
            }
        }
    }));
    context.subscriptions.push(vscode.commands.registerCommand('spxDebug.attachGoHost', async () => {
        const active = vscode.debug.activeDebugSession;
        const parent = active?.type === 'spx-native' ? active.parentSession : active;
        if (parent?.type !== 'spx') {
            return vscode.window.showInformationMessage('Start or select an SPX script debug session first.');
        }
        const script = scriptSession(parent);
        const engine = availableEngine(script);
        if (!engine) {
            return vscode.window.showInformationMessage('Start a local SPX game with debugging enabled before attaching to its Go host.');
        }
        if (engine.host) {
            return vscode.window.showInformationMessage('The Go host debugger is already attached or starting.');
        }
        const settings = vscode.workspace.getConfiguration('spxDebug', script.folder?.uri);
        const host = nativeAdapter(settings, engine);
        engine.host = host;
        let started = false;
        try {
            started = await vscode.debug.startDebugging(script.folder, {
                type: 'spx-native', name: 'SPX: Go Host', request: 'attach', pid: engine.pid,
                mode: host.mode, guessSubstitutePath: host.mode === 'remote' ? guessSubstitutePath(script.folder) : undefined
            }, { parentSession: parent, compact: false });
            // A restart may have invalidated the PID while the debugger was attaching.
            if (started && (host.stopping || availableEngine(script)?.host !== host)) {
                await detach(script, host);
                return false;
            }
            return started;
        } finally {
            if (!started && engine.host === host) engine.host = undefined;
        }
    }));
}

function availableEngine(script) {
    return script.closing.size === 0 ? script.engine : undefined;
}

// Each process event identifies a new engine, even when the editor session is reused.
function trackScript(script) {
    function clearTerminations(restartSeq) {
        for (const [seq, request] of script.closing) {
            // A terminated event can precede the response to a later terminate.
            const ended = restartSeq === undefined ? request.acknowledged : seq < restartSeq;
            if (request.command === 'terminate' && ended) script.closing.delete(seq);
        }
    }
    return {
        onWillReceiveMessage(msg) {
            if (msg.type === 'request' && ['restart', 'disconnect', 'terminate'].includes(msg.command)) {
                // Release an attached host before the adapter waits for the game.
                // A rejected restart keeps the same engine and can attach again.
                script.closing.set(msg.seq, { command: msg.command, acknowledged: false });
                detach(script, script.engine?.host);
            }
        },
        onDidSendMessage(msg) {
            if (msg.type === 'response') {
                const request = script.closing.get(msg.request_seq);
                if (!request || request.command !== msg.command) return;
                if (msg.success && msg.command !== 'restart') {
                    request.acknowledged = true;
                    return;
                }
                script.closing.delete(msg.request_seq);
                if (msg.success) {
                    // Restart can reap the old engine without sending its terminated event.
                    setEngine(script);
                    clearTerminations(msg.request_seq);
                }
            } else if (msg.type === 'event' && ['process', 'exited', 'terminated'].includes(msg.event)) {
                setEngine(script, msg.event === 'process' ? localEngine(msg.body) : undefined);
                if (msg.event === 'terminated') clearTerminations();
            }
        },
        onExit() { setEngine(script); }
    };
}

function detach(script, host) {
    const child = host?.session;
    if (!child) return host?.stopping;
    // The script adapter owns the engine. A host attach must only detach.
    return host.stopping ??= child.customRequest('disconnect', { terminateDebuggee: false }).catch(error => {
        if (script.engine?.host === host) {
            host.stopping = undefined;
            console.warn(`Could not detach the SPX Go debugger from PID ${child.configuration.pid}:`, error);
        }
    });
}

function setEngine(script, engine) {
    const host = script.engine?.host;
    script.engine = engine;
    detach(script, host);
}

function findExecutable(command) {
    const candidates = path.isAbsolute(command) ? [command] : (process.env.PATH ?? '')
        .split(path.delimiter).filter(dir => path.isAbsolute(dir)).map(dir => path.join(dir, command));
    for (const candidate of candidates) {
        try {
            fs.accessSync(candidate, fs.constants.X_OK);
            if (fs.statSync(candidate).isFile()) return fs.realpathSync(candidate);
        } catch { /* Try the next PATH entry. */ }
    }
}

// The debug installer places both the Delve helper and GDB toolchain record
// next to the CLI binary, including when the editor finds spx via a symlink.
function cliCompanion(settings, name) {
    let command = settings.get('executable', 'spx');
    if (process.platform === 'win32' && !command.toLowerCase().endsWith('.exe')) command += '.exe';
    const cli = findExecutable(command);
    return cli && path.join(path.dirname(cli), name);
}

function windowsGoAdapter(settings) {
    // GDB discovers the Go DLL in the native engine and relocates its DWARF.
    const gdb = settings.get('gdbPath');
    if (gdb && !path.isAbsolute(gdb)) {
        throw new Error('Set spxDebug.gdbPath to the absolute path of gdb.exe.');
    }
    const executable = findExecutable(gdb || 'gdb.exe');
    if (!executable) {
        throw new Error('Install GDB with Python/DAP support and set spxDebug.gdbPath to gdb.exe.');
    }
    const args = ['--quiet', '--interpreter=dap'];
    const toolchain = cliCompanion(settings, 'spxgodebug.goroot');
    let goroot;
    if (toolchain) {
        try {
            goroot = fs.readFileSync(toolchain, 'utf8').trim();
        } catch (err) {
            if (err.code !== 'ENOENT') throw err;
        }
    }
    if (goroot && path.isAbsolute(goroot) && !/[;\r\n]/.test(goroot)) {
        // Trust only the local Go installation's pretty printers. GDB loads
        // them when the bridge names that same file in its DWARF.
        const script = path.join(goroot, 'src', 'runtime', 'runtime-gdb.py');
        if (fs.existsSync(script)) args.push('-iex', 'add-auto-load-safe-path ' + script.replaceAll('\\', '/'));
    }
    return new vscode.DebugAdapterExecutable(executable, args);
}

function guessSubstitutePath(folder) {
    // Preserve the editor's spelling: a workspace may be a symlink or another
    // checkout of the module whose build path is recorded in the Go DWARF.
    const folders = vscode.workspace.workspaceFolders ?? [];
    function isHostPath(uri) {
        return path.isAbsolute(uri.fsPath) && (uri.scheme === 'file' ||
            (uri.scheme === 'vscode-remote' && folders.some(f => f.uri.scheme === uri.scheme && f.uri.authority === uri.authority)));
    }
    const dirs = [], otherDirs = [];
    for (const bp of vscode.debug.breakpoints) {
        const uri = bp.location?.uri;
        if (!bp.enabled || !uri || !isHostPath(uri) || !uri.fsPath.endsWith('.go')) continue;
        // When two checkouts have breakpoints for the same module, prefer the
        // one in this script session's folder.
        const inSession = folder && vscode.workspace.getWorkspaceFolder(uri)?.index === folder.index;
        (inSession ? dirs : otherDirs).push(path.dirname(uri.fsPath));
    }
    dirs.push(...otherDirs);
    if (folder && isHostPath(folder.uri)) dirs.push(folder.uri.fsPath);
    for (const f of folders) if (isHostPath(f.uri)) dirs.push(f.uri.fsPath);

    const modules = Object.create(null);
    const seen = new Set();
    for (let dir of dirs) {
        while (!seen.has(dir)) {
            seen.add(dir);
            let manifest;
            try {
                manifest = fs.readFileSync(path.join(dir, 'go.mod'), 'utf8');
            } catch (err) {
                if (err.code !== 'ENOENT' && err.code !== 'ENOTDIR') break;
                dir = path.dirname(dir);
                continue;
            }
            const module = /^[ \t]*module[ \t]+(?:"([^"\r\n]+)"|([^\s"]+))/m.exec(manifest);
            if (module) modules[module[1] ?? module[2]] ??= dir;
            break;
        }
    }
    if (Object.keys(modules).length) return { ClientModuleDirectories: modules };
}

function nativeAdapter(settings, engine) {
    const executable = settings.get('lldbDapPath');
    if (process.platform === 'linux' && engine.socket) {
        if (executable) {
            vscode.window.showInformationMessage('Attaching through the engine’s Delve supervisor. Linux can block the configured LLDB from attaching outside the engine’s process tree.');
        }
        return { descriptor: new vscode.DebugAdapterNamedPipeServer(engine.socket), mode: 'remote' };
    }
    if (executable) {
        if (!path.isAbsolute(executable)) {
            throw new Error('Set spxDebug.lldbDapPath to the absolute path of lldb-dap.');
        }
        return { descriptor: new vscode.DebugAdapterExecutable(executable) };
    }
    if (process.platform === 'win32') {
        return { descriptor: windowsGoAdapter(settings) };
    }
    if (process.platform === 'darwin' || process.platform === 'linux') {
        const companion = cliCompanion(settings, 'spxgodebug');
        const helper = companion && findExecutable(companion);
        if (helper) {
            return { descriptor: new vscode.DebugAdapterExecutable(helper, [String(engine.pid)]), mode: 'remote' };
        }
        throw new Error('Could not find spxgodebug next to spx. Run SPX_GO_DEBUG=1 make install and set spxDebug.executable to the installed CLI in User Settings.');
    }
    return { descriptor: new vscode.DebugAdapterExecutable('lldb-dap') };
}

// Run Without Debugging still reports a local process for the editor.
function localEngine(body) {
    const { systemProcessId: pid, isLocalProcess, spxGoHostDebuggable, spxGoHostSocket } = body ?? {};
    if (spxGoHostDebuggable === false || isLocalProcess !== true || !Number.isSafeInteger(pid) || pid <= 0) return;
    const socket = typeof spxGoHostSocket === 'string' && path.isAbsolute(spxGoHostSocket)
        ? spxGoHostSocket : undefined;
    return { pid, socket };
}

module.exports = { registerGoHostDebugger };
