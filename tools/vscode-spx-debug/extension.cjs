const fs = require('node:fs');
const path = require('node:path');
const vscode = require('vscode');
const { registerGoHostDebugger } = require('./native.cjs');

const assetIndexes = ['index.json', 'index_pack.json'];

function activate(context) {
    // Workspace launches may not have a workspaceFolder. Keep the same folder
    // for the script adapter, Go source mapping, and subsequent host attaches.
    const scripts = new WeakMap();
    function scriptSession(session) {
        let script = scripts.get(session);
        if (!script) {
            const folder = session.workspaceFolder ?? projectFolder(session.configuration.projectDir) ?? activeFolder();
            script = { folder, closing: new Map() };
            scripts.set(session, script);
        }
        return script;
    }
    registerGoHostDebugger(context, scriptSession);
    context.subscriptions.push(vscode.debug.registerDebugConfigurationProvider('spx', configurationProvider));
    context.subscriptions.push(vscode.debug.registerDebugAdapterDescriptorFactory('spx', {
        createDebugAdapterDescriptor(session) {
            if (session.configuration.request === 'attach') {
                return new vscode.DebugAdapterServer(session.configuration.port ?? 4711, '127.0.0.1');
            }
            const { folder } = scriptSession(session);
            if (!folder && !path.isAbsolute(session.configuration.projectDir)) {
                throw new Error('Open a file in the target workspace folder or set an absolute projectDir.');
            }
            const settings = vscode.workspace.getConfiguration('spxDebug', folder?.uri);
            const args = folder ? ['debug', '--path', folder.uri.fsPath] : ['debug'];
            return new vscode.DebugAdapterExecutable(settings.get('executable', 'spx'), args);
        }
    }));
    context.subscriptions.push(vscode.commands.registerCommand('spxDebug.attach', () =>
        vscode.debug.startDebugging(activeFolder(), {
            type: 'spx', request: 'attach', name: 'SPX: Attach to spx run'
        })));
}

const configurationProvider = {
    resolveDebugConfiguration(folder, config) {
        if (!config.type) {
            config = { type: 'spx', request: 'launch', name: 'SPX: Run current project' };
        }
        if (config.request === 'launch' && !config.projectDir) {
            config.projectDir = activeProject(folder);
        }
        return config;
    },
    async resolveDebugConfigurationWithSubstitutedVariables(folder, config) {
        if (config.request === 'attach' && !config.pairingToken) {
            const code = await vscode.window.showInputBox({
                prompt: 'Paste the pairing code (port/token) printed by spx run --debug',
                password: true,
                validateInput(value) {
                    const match = /^(\d{1,5})\/[a-z0-9]+$/i.exec(value.trim());
                    if (!match || +match[1] < 1 || +match[1] > 65535) return 'Enter the full port/token pairing code.';
                    if (config.port && +match[1] !== config.port) return `Expected a pairing code for port ${config.port}.`;
                }
            });
            if (code === undefined) return undefined;
            const [port, token] = code.trim().split('/');
            config.port = Number(port);
            config.pairingToken = token;
        }
        return config;
    }
};

// A workspace-level launch can arrive without a folder, even when one is open.
function activeFolder() {
    const uri = vscode.window.activeTextEditor?.document.uri;
    const folders = vscode.workspace.workspaceFolders;
    return (uri && vscode.workspace.getWorkspaceFolder(uri)) ??
        (folders?.length === 1 ? folders[0] : undefined);
}

function activeProject(folder) {
    const document = vscode.window.activeTextEditor?.document;
    const root = (folder ?? activeFolder())?.uri.fsPath;
    const useActive = document && /\.(spx|xgo)$/.test(document.uri.path) &&
        (!folder || vscode.workspace.getWorkspaceFolder(document.uri)?.uri.toString() === folder.uri.toString());
    let dir = useActive ? path.dirname(document.uri.fsPath) : root;
    while (dir) {
        if (assetIndexes.some(name => fs.existsSync(path.join(dir, 'assets', name)))) {
            return dir;
        }
        const parent = path.dirname(dir);
        if (dir === root || dir === parent) {
            break;
        }
        dir = parent;
    }
    throw new Error('Open a .spx or .xgo file from the game or set projectDir in launch.json.');
}

function projectFolder(project) {
    if (!project || !path.isAbsolute(project)) return;
    // The paths belong to the extension host, including in remote workspaces.
    let owner;
    for (const folder of vscode.workspace.workspaceFolders ?? []) {
        const rel = path.relative(folder.uri.fsPath, project);
        if (rel === '..' || rel.startsWith('..' + path.sep) || path.isAbsolute(rel)) continue;
        if (!owner || folder.uri.fsPath.length > owner.uri.fsPath.length) owner = folder;
    }
    return owner;
}

module.exports = { activate };
