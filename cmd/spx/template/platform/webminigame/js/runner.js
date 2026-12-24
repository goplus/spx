import "./adpter";
import GodotSDK from "./sdk";
import "./engine";
import * as fflateModule from "./fflate";
import "./project-archive";

class MiniGameRunner {
    constructor() {
        this.godotSdk = new GodotSDK();
        GameGlobal.godotSdk = this.godotSdk;
        this.gameRunner = null;
        this.syncfsInterval = null;
    }

    async onGameStart() {
        console.log('Game started')
        const syncFiles = () => this.godotSdk.syncfs(() => {}, error => console.error(error));
        syncFiles();
        if (this.syncfsInterval != null) {
            clearInterval(this.syncfsInterval);
        }
        this.syncfsInterval = setInterval(syncFiles, 5000)
    }

    async startGame(onProgress) {
        const response = await fetch("engine/game.zip");
        if (!response.ok) {
            throw new Error(`Failed to fetch engine/game.zip: HTTP ${response.status}`);
        }
        const zipped = await response.arrayBuffer();
        // The UMD bundle exports through module.exports in CommonJS hosts.
        const fflate = globalThis.fflate || fflateModule.default || fflateModule;
        const files = globalThis.unpackSpxProject(zipped, fflate);
        const config = {
            projectName: "spx_game",
            onProgress,
            gameCanvas: canvas,
            logLevel: 0,
            isRuntimeMode: true,
            assetURLs: {
                "engine.zip": "engine/engine.zip",
                "game.zip": "engine/game.zip",
                "ispx.wasm": "engine/ispx.wasm",
                "engine.wasm": "engine/engine.wasm",
            },
        };
        if (this.gameRunner == null) {
            this.gameRunner = new globalThis.GameRunner(config);
            self.gdspx_on_runtime_reset = code => this.gameRunner.onRuntimeReset(code);
        } else {
            this.gameRunner.config.onProgress = onProgress;
            if (this.gameRunner.engine) await this.gameRunner.ResetGame();
        }
        await this.gameRunner.InitEngine();
        await this.gameRunner.InitGame(files);
        await this.gameRunner.StartGame();
        await this.onGameStart();
    }
}

export default MiniGameRunner;
