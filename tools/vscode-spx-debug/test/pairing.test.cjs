// SPDX-License-Identifier: Apache-2.0
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const test = require('node:test');
const vm = require('node:vm');

function pairingUI(showInputBox) {
    let attach, provider, factory;
    const vscode = {
        window: { showInputBox },
        workspace: { getConfiguration: () => ({ get: (_, fallback) => fallback }) },
        commands: { registerCommand(name, handler) { if (name === 'spxDebug.attach') attach = handler; } },
        debug: {
            registerDebugConfigurationProvider(type, p) { if (type === 'spx') provider = p; },
            registerDebugAdapterDescriptorFactory(type, f) { if (type === 'spx') factory = f; },
            startDebugging(folder, config) {
                const resolved = provider.resolveDebugConfiguration(folder, config);
                return provider.resolveDebugConfigurationWithSubstitutedVariables(folder, resolved);
            }
        },
        DebugAdapterServer: class { constructor(port, host) { Object.assign(this, { port, host }); } },
        DebugAdapterExecutable: class { constructor(command, args) { Object.assign(this, { command, args }); } }
    };
    const extension = {};
    const source = fs.readFileSync(require.resolve('../extension.cjs'), 'utf8');
    vm.compileFunction(source, ['module', 'require'])(extension, name => {
        if (name === 'vscode') return vscode;
        if (name === './native.cjs') return { registerGoHostDebugger() {} };
        return require(name);
    });
    extension.exports.activate({ subscriptions: [] });
    return { attach, provider, factory, window: vscode.window, workspace: vscode.workspace };
}

const token = 'ABCD2345EFGHJKLMNPQRSTUVWX';

test('launch passes the workspace to the adapter and preserves the DAP project path', async () => {
    const { provider, factory } = pairingUI();
    const workspace = path.resolve('work space');
    const folder = { uri: { fsPath: workspace } };
    const projectDir = 'link' + path.sep + '..';
    const config = await provider.resolveDebugConfigurationWithSubstitutedVariables(folder, { request: 'launch', projectDir });
    assert.equal(config.projectDir, projectDir);
    const descriptor = workspaceFolder => factory.createDebugAdapterDescriptor({ workspaceFolder, configuration: config });
    assert.deepEqual(Array.from(descriptor(folder).args), ['debug', '--path', workspace]);
    assert.throws(() => descriptor(undefined), /absolute projectDir/);
    config.projectDir = workspace;
    assert.deepEqual(Array.from(descriptor(undefined).args), ['debug']);
});

test('a workspace launch keeps its folder when focus moves between projects', () => {
    const ui = pairingUI();
    const folders = ['root', 'root/game', 'other'].map(dir => ({ uri: { fsPath: path.resolve(dir) } }));
    ui.workspace.workspaceFolders = folders;
    ui.workspace.getWorkspaceFolder = uri => folders.find(f => f.uri === uri);
    ui.window.activeTextEditor = { document: { uri: folders[2].uri } };
    const descriptor = (session) => ui.factory.createDebugAdapterDescriptor(session);
    const absolute = { configuration: { request: 'launch', projectDir: path.resolve('root/game/demo') } };
    assert.deepEqual(Array.from(descriptor(absolute).args), ['debug', '--path', folders[1].uri.fsPath]);

    const relative = { configuration: { request: 'launch', projectDir: 'demo' } };
    assert.deepEqual(Array.from(descriptor(relative).args), ['debug', '--path', folders[2].uri.fsPath]);
    ui.window.activeTextEditor.document.uri = folders[0].uri;
    assert.deepEqual(Array.from(descriptor(relative).args), ['debug', '--path', folders[2].uri.fsPath]);
});

test('the attach command passes the paired port and token to the local adapter', async () => {
    const code = ' 51337/' + token + ' ';
    const ui = pairingUI(options => {
        assert.equal(options.password, true);
        assert.equal(options.validateInput(code), undefined);
        return code;
    });
    const config = await ui.attach();
    assert.equal(config.type, 'spx');
    assert.equal(config.request, 'attach');
    assert.equal(config.port, 51337);
    assert.equal(config.pairingToken, token);
    const server = ui.factory.createDebugAdapterDescriptor({ configuration: { ...config, host: 'example.invalid' } });
    assert.equal(server.host, '127.0.0.1');
    assert.equal(server.port, config.port);
});

test('a configured port must match the pairing code and cancelling aborts attach', async () => {
    const ui = pairingUI(({ validateInput }) => {
        for (const invalid of ['4711', '0/' + token, '65536/' + token, '4711/', '4712/' + token]) {
            assert.ok(validateInput(invalid), 'accepted invalid pairing code ' + invalid);
        }
        assert.equal(validateInput('4711/' + token), undefined);
        return undefined;
    });
    const config = { type: 'spx', request: 'attach', port: 4711 };
    assert.equal(await ui.provider.resolveDebugConfigurationWithSubstitutedVariables(undefined, config), undefined);
    assert.equal(config.pairingToken, undefined);
});
