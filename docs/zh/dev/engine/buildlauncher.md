# `spx buildlauncher`

`spx buildlauncher` 不启动 Godot，也不构建或运行 XGo project driver，直接
生成包含 Engine、PCK、bridge 和项目归档的自包含 host launcher。

```bash
spx buildlauncher --path ./game
spx buildlauncher --path ./game -o ./bin/game
```

默认输出为 `./game/.builds/game`（Windows 自动加 `.exe`）。相对 `-o` 路径
相对于当前目录解析。命令在目标目录内私有 staging 目录构建，验证成功后原子
替换旧文件；构建失败不会破坏旧产物。输出不能覆盖 `.spx` 源码、项目配置、
module 元数据、选中的 bridge 源码或 pack 目录。

目标 module 必须包含 `gox.mod` 或 `gop.mod`，其中声明 `.spx` project 和
`pack`。所有顶层 `.spx` 文件以及 pack 目录下的文件都会进入 launcher。
bridge 使用当前 Go graph 选中的 SPX module 构建，支持 module cache、main
module 和 local replacement，不依赖本地 XGo driver。
命令固定本次调用的 `GOWORK` 和 `GOFLAGS`，并在 bridge 与 launcher 构建前后
校验 module 选择和 graph 元数据；bridge 与 payload 通过内容摘要绑定。

显式设置的 `SPX_RUNTIME_LOCAL_MANIFEST` 或 `SPX_RUNTIME_ASSET_DIR` 优先，校验失败时立即报错。
其他情况优先使用已校验的发布缓存或下载。只有 Go 模块图选中了 SPX 源码工作树，且运行时尚未发布
或无法获取时，才会查找本地安装。显式指定的 `SPX_BIN` 绝对路径优先。未指定时，如果当前 CLI
所在的自定义目录已通过 `make install` 注册给该工作树，就使用该目录。其余情况使用所选工作树的 `.spx/bin`。

启动器先检查所选目录内
`.spx-runtime/` 中的本地清单，缺少清单时才直接查找对应版本的 Engine 与 PCK。两者必须是普通非符号
链接文件，打包前会重新计算摘要。文件不存在时应在 SPX checkout 执行
`make dev`；`buildlauncher` 不会隐式启动 Godot 编译。设置
`SPX_RUNTIME_OFFLINE=1` 后不访问网络，只尝试 cache 和本地回退。
