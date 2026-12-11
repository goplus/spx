#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail

extension=$(cd "$(dirname "$0")/.." && pwd)
repo=$(cd "$extension/../.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cd "$work"

cp "$extension"/test/vscode/package{,-lock}.json .
npm ci
# Install the published packager with the dependency lock from its release commit.
mkdir vsce
vsce_archive=$(npm pack --ignore-scripts --silent @vscode/vsce@3.7.1)
node -e '
    const archive = require("node:fs").readFileSync(process.argv[1]);
    const digest = require("node:crypto").createHash("sha256").update(archive).digest("hex");
    require("node:assert/strict").equal(digest, process.argv[2]);
' "$vsce_archive" aebab0210edcc5ddc5d3c90f420ba283dd6552968448714640fb78c2a0c4ce35
tar -xzf "$vsce_archive" -C vsce --strip-components=1
curl -fsSL --retry 3 https://raw.githubusercontent.com/microsoft/vscode-vsce/44181d1a5a01eb1f69f0fa1b2305aefc2b6dc092/package-lock.json -o vsce/package-lock.json
npm ci --prefix vsce --omit=dev --omit=optional --ignore-scripts
(cd "$extension" && node "$work/vsce/vsce" package --no-dependencies --out "$work/spx-debug.vsix")
node - "$repo" "$extension" <<'JS'
const fs = require('node:fs');
const path = require('node:path');
const { runTests, runVSCodeCommand } = require('@vscode/test-electron');
const [repo, extension] = process.argv.slice(2);
async function main() {
    const version = '1.105.1';
    const profile = path.resolve('profile');
    const profileArg = '--user-data-dir=' + profile;
    if (process.platform === 'linux') {
        fs.mkdirSync(path.join(profile, 'User'), { recursive: true });
        // An attempt to launch LLDB directly would fail the Go breakpoint test.
        fs.writeFileSync(path.join(profile, 'User/settings.json'), JSON.stringify({ 'spxDebug.lldbDapPath': '/bin/false' }));
    }
    await runVSCodeCommand([profileArg, '--install-extension', path.resolve('spx-debug.vsix')], { version });
    const test = path.join(extension, 'test', 'vscode');
    // Exercise Delve against a source checkout distinct from the bridge build.
    let editorRoot = repo;
    if (process.platform !== 'win32') {
        editorRoot = path.resolve('editor checkout');
        for (const file of ['go.mod', 'sprite_clone.go', 'tutorial/05-Animation']) {
            fs.cpSync(path.join(repo, file), path.join(editorRoot, file), { recursive: true });
        }
    }
    const workspace = path.resolve('game.code-workspace');
    const games = path.resolve('games');
    const cloneProject = path.join(games, '03-Clone');
    fs.cpSync(path.join(repo, 'tutorial/03-Clone'), cloneProject, { recursive: true });
    // Trigger the tutorial's clone callback without mouse input.
    fs.writeFileSync(path.join(cloneProject, 'startup.xgo'), `import "os"
func readyToClone() bool {
    if os.Getenv("SPX_DEBUG_ADDR") == "" {
        println("Game running without a script probe")
    }
    return true
}
`);
    fs.appendFileSync(path.join(cloneProject, 'Calf.spx'), '\nonStart => { if readyToClone() { clone } }\n');
    fs.writeFileSync(workspace, JSON.stringify({
        folders: [{ path: editorRoot }, { path: games }],
        settings: {
            'spxDebug.executable': './workspace-cli',
            'spxDebug.gdbPath': './workspace-gdb',
            'spxDebug.lldbDapPath': './workspace-lldb'
        }
    }));
    await runTests({
        version, extensionDevelopmentPath: test, extensionTestsPath: path.join(test, 'clone.js'),
        launchArgs: [workspace, profileArg, '--disable-workspace-trust', '--disable-gpu']
    });
}
main().catch(error => { console.error(error); process.exitCode = 1; });
JS
