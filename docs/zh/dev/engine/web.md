### web 平台模式实现注意事项

#### 0. Web 平台注意事项

- 如果使用了 cgo，将无法生成 wasm；Web 相关代码需要通过条件编译绕开 cgo。
- Go 生成的 wasm 默认不能和 C++ 的 wasm 直接拼接，需要使用 JavaScript 胶水代码进行组合。
- `normal`、`minigame` 和 `miniprogram` 都使用单线程构建（`threads=no`）。准备、构建和导出时应使用相同模式。

#### 1. 普通模式(normal)

普通浏览器项目默认使用此模式。

```sh
make setup-web MODE=normal
make build-web MODE=normal
make export-web MODE=normal
```

[Web 预览自动刷新](./live_reload.md)

#### 2. 小游戏模式(minigame)
1. 单线程；当前构建配置对小游戏使用 `threads=no`。如果使用旧的 Godot 4.2.2 构建，应先确认小游戏导出兼容性；仓库当前内置版本为 Godot 4.4.1。
2. 微信平台的包体限制可能调整，不能把 30M 当作永久规则。导出流程在压缩模式下会将 wasm 压缩为 Brotli；可用 `-build=fast` 跳过压缩以加快本地调试。
3. 音频需要特殊处理；Godot Web 音频驱动同时包含 AudioWorklet 和 ScriptProcessor 路径，小游戏适配层需要提供兼容的音频上下文，最终使用哪条路径取决于目标运行时能力。
4. Go WASM 启动需要兼容层。小游戏导出会将与 `ispx.wasm` 配套安装的 `go.wasm.exec.js` 合并到 `js/engine.js`。
5. 文件系统和 wasm 加载机制需要通过小游戏适配层处理。适配层把 `GameGlobal.WebAssembly` 指向 `WXWebAssembly`；Go 启动代码使用一个仅用于通过当前运行时类型检查的兼容 facade，并非原生 `WebAssembly.Instance`。详见[小游戏 Go WASM 兼容层](./web_minigame_go_wasm_adapter.md)。

#### 3. 小程序模式(miniprogram)
1. 借用 web-view 实现（是否可用取决于微信账号和平台限制）。
2. 因为微信小程序的限制，消息传递机制需要特别处理：
 - 小程序 -> web-view 需要通过 url参数 进行传递
 - web-view -> 小程序 需要通过 postMessage 进行传递（但是只能在特定时机生效）

#### 4. Web 截图接入

如果需要在外部页面中接入帧末截图、baseline/runs 保存或截图对比，请参考：

- [Web 端截图接入说明](./web_capture.md)

### web平台适配代码规范
`cmd/spx/template/platform/` 目录下是多平台的适配代码
其中 `cmd/spx/template/platform/web` 目录是web平台的公共代码
- `webnormal` 是普通模式
- `webminigame` 是小游戏模式
- `webminiprogram` 是小程序模式






