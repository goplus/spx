// SPDX-License-Identifier: Apache-2.0
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { setTimeout: delay } = require('node:timers/promises');
const vscode = require('vscode');

const timeout = 90000;

function timed(description, operation) {
    let timer;
    const deadline = new Promise((_, reject) => {
        timer = setTimeout(() => reject(new Error(`Timed out waiting for ${description}`)), timeout);
    });
    return Promise.race([operation, deadline]).finally(() => clearTimeout(timer));
}

function breakpoint(root, file, statement) {
    const uri = vscode.Uri.file(path.join(root, file));
    const line = fs.readFileSync(uri.fsPath, 'utf8').split(/\r?\n/).findIndex(text => text.trim() === statement);
    assert.ok(line >= 0, `missing ${statement} in ${file}`);
    return new vscode.SourceBreakpoint(new vscode.Location(uri, new vscode.Position(line, 0)));
}

async function evaluate({ session, frame }, expression, context = 'watch') {
    const { result } = await session.customRequest('evaluate', { expression, frameId: frame.id, context });
    return result;
}

async function checkScriptFields(stop) {
    const { session, frame } = stop;
    const { scopes: [scope] } = await session.customRequest('scopes', { frameId: frame.id });
    const children = async ref => (await session.customRequest('variables', { variablesReference: ref })).variables;
    const vars = await children(scope.variablesReference);
    const receiver = vars.find(v => v.name === 'this');
    assert.ok(receiver?.variablesReference > 0, 'expected an expandable sprite receiver');
    const fields = await children(receiver.variablesReference);
    for (const name of ['id', 'gid']) {
        assert.equal(vars.find(v => v.name === name)?.value, '1');
        assert.equal(fields.find(v => v.name === name)?.value, '1');
        for (const [context, expression] of [['hover', name], ['watch', name], ['watch', `this.${name}`]]) {
            assert.equal(await evaluate(stop, expression, context), '1', expression);
        }
    }
    console.log(`Calf.spx:${frame.line} id=1, gid=1 in Variables, Watch and hover`);
}

exports.run = async function () {
    const [checkout, games] = vscode.workspace.workspaceFolders;
    const root = checkout.uri.fsPath;
    const extension = vscode.extensions.getExtension('goplus.spx-debug');
    assert.ok(extension, 'the installed SPX VSIX is missing');
    assert.notEqual(fs.realpathSync(extension.extensionPath), fs.realpathSync(path.resolve(__dirname, '../..')));
    await extension.activate();
    const scriptPoint = breakpoint(root, 'tutorial/05-Animation/Bullet.spx', 'clone');
    const goPoint = breakpoint(root, 'sprite_clone.go', 'if !shapes.reserveClone() {');
    const cloneProject = path.join(games.uri.fsPath, '03-Clone');
    const startupPoint = breakpoint(cloneProject, 'startup.xgo', 'if os.Getenv("SPX_DEBUG_ADDR") == "" {');
    const fieldPoint = breakpoint(cloneProject, 'Calf.spx', 'step 50');

    const events = [];
    const noDebugName = 'Run without debugging';
    const tracker = vscode.debug.registerDebugAdapterTrackerFactory('*', {
        createDebugAdapterTracker(session) {
            let output = '';
            return {
                onDidSendMessage(msg) {
                    if (msg.type !== 'event') return;
                    if (msg.event === 'output') {
                        console.log(`[${session.type}] ${msg.body.output.trimEnd()}`);
                        if (session.name === noDebugName) {
                            output += msg.body.output;
                            if (output.includes('Game running without a script probe')) {
                                events.push({ session, event: 'game marker' });
                                output = '';
                            }
                        }
                    } else if (['process', 'stopped'].includes(msg.event)) {
                        events.push({ session, event: msg.event, body: msg.body });
                    }
                }
            };
        }
    });
    async function take(type, event) {
        const end = Date.now() + timeout;
        while (Date.now() < end) {
            const i = events.findIndex(e => e.session.type === type && e.event === event);
            if (i >= 0) return events.splice(i, 1)[0];
            await delay(50);
        }
        throw new Error(`Timed out waiting for ${type} ${event}; pending ${events.map(e => e.session.type + '/' + e.event)}`);
    }
    async function stoppedAt(type, point) {
        const { session, body } = await take(type, 'stopped');
        assert.equal(body.reason, 'breakpoint');
        if (type === 'spx-native' && session.configuration.mode === 'remote') {
            const { threads } = await session.customRequest('threads');
            assert.ok(body.threadId > 0 && threads.some(t => t.id === body.threadId && !t.name.includes('Dummy')),
                `Go host breakpoint has no matching goroutine: ${JSON.stringify({ body, threads })}`);
        }
        const { stackFrames } = await session.customRequest('stackTrace', { threadId: body.threadId, levels: 1 });
        const frame = stackFrames[0];
        assert.equal(fs.realpathSync(frame.source.path), fs.realpathSync(point.location.uri.fsPath));
        assert.equal(frame.line, point.location.range.start.line + 1);
        return { session, frame, threadId: body.threadId };
    }

    async function breakAndLaunch(name, point) {
        const editor = await vscode.window.showTextDocument(point.location.uri, { selection: point.location.range });
        assert.equal(editor.document.languageId, 'gop', 'XGo language services must still match the script');
        const debuggerType = extension.packageJSON.contributes.debuggers.find(d => d.type === 'spx');
        assert.ok(debuggerType.languages.includes(editor.document.languageId), 'F5 must offer SPX for the active script');
        await vscode.commands.executeCommand('editor.debug.action.toggleBreakpoint');
        const gameFolder = vscode.workspace.getWorkspaceFolder(point.location.uri);
        assert.ok(await vscode.debug.startDebugging(gameFolder, { type: 'spx', request: 'launch', name, headless: true }));
    }

    const previousBreakpoints = new Set(vscode.debug.breakpoints);
    let script;
    try {
        vscode.debug.addBreakpoints([fieldPoint]);
        await breakAndLaunch('Script fields', startupPoint);
        script = (await take('spx', 'process')).session;
        const startup = await stoppedAt('spx', startupPoint);
        console.log(`Stopped in ${startup.frame.name} at startup.xgo:${startup.frame.line}`);
        await script.customRequest('continue', { threadId: startup.threadId });
        await checkScriptFields(await stoppedAt('spx', fieldPoint));
        await vscode.debug.stopDebugging(script);
        script = undefined;

        assert.ok(await vscode.debug.startDebugging(games,
            { type: 'spx', request: 'launch', name: noDebugName, projectDir: cloneProject, headless: true }, { noDebug: true }));
        const plain = await take('spx', 'process');
        script = plain.session;
        assert.ok(plain.body.systemProcessId > 0);
        assert.equal(plain.body.spxGoHostDebuggable, false);
        assert.equal((await take('spx', 'game marker')).session.id, script.id);
        await vscode.debug.stopDebugging(script);
        script = undefined;
        vscode.debug.removeBreakpoints([fieldPoint]);

        vscode.debug.addBreakpoints([goPoint]);
        await breakAndLaunch('Clone acceptance', scriptPoint);
        let previousPID;
        for (let run = 1; run <= 2; run++) {
            const { session, body } = await take('spx', 'process');
            script = session;
            const pid = body.systemProcessId;
            assert.equal(body.spxGoHostDebuggable, true);
            assert.ok(pid > 0 && pid !== previousPID, `expected a new Godot process, got ${pid}`);
            previousPID = pid;
            const stopped = await stoppedAt('spx', scriptPoint);
            assert.ok(await vscode.commands.executeCommand('spxDebug.attachGoHost'), 'Go host attach failed');
            if (process.platform === 'win32') {
                const entry = await take('spx-native', 'stopped');
                assert.equal(entry.session.configuration.pid, pid);
                assert.notEqual(entry.body.reason, 'breakpoint');
                await entry.session.customRequest('continue', { threadId: entry.body.threadId });
            }
            await script.customRequest('continue', { threadId: stopped.threadId });
            const host = await stoppedAt('spx-native', goPoint);
            if (process.platform === 'linux') {
                assert.equal(vscode.workspace.getConfiguration('spxDebug', checkout.uri).get('lldbDapPath'), '/bin/false');
                assert.ok(path.isAbsolute(body.spxGoHostSocket));
                assert.equal(host.session.configuration.mode, 'remote');
            }
            assert.equal(host.session.configuration.pid, pid);
            assert.equal(host.session.parentSession.id, script.id);
            assert.match(host.frame.name, /\bcreateRuntimeClone\b/);
            const name = await evaluate(host, 'src.name');
            const pending = await evaluate(host, 'shapes.pendingClones');
            // Delve quotes strings and GDB displays their contents directly.
            assert.match(name, /^(Bullet|"Bullet")$/);
            assert.equal(pending, '0');
            console.log(`Run ${run}: Godot PID ${pid}, Bullet.spx:${scriptPoint.location.range.start.line + 1} -> ${host.frame.name}:${host.frame.line}, src.name=${name}, shapes.pendingClones=${pending}`);
            if (run === 1) {
                await timed('script restart', script.customRequest('restart'));
            } else {
                // Rejecting a restart while Go is stopped must leave this game
                // running. Its next clone hits the same script breakpoint.
                await assert.rejects(timed('restart rejection',
                    script.customRequest('restart', { arguments: { headless: 'invalid' } })), /headless/i);
                assert.equal((await stoppedAt('spx', scriptPoint)).session.id, script.id);
                console.log(`Rejected restart: Godot PID ${pid} continued to the next script breakpoint`);
            }
        }
    } finally {
        if (script) await timed('script session shutdown', vscode.debug.stopDebugging(script));
        tracker.dispose();
        vscode.debug.removeBreakpoints(vscode.debug.breakpoints.filter(bp => !previousBreakpoints.has(bp)));
    }
};
