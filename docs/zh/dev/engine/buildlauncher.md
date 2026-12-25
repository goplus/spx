# `spx buildlauncher`

`spx buildlauncher` 不启动 Godot，也不构建或运行 XGo project driver，直接
生成包含 Engine、PCK、bridge 和项目归档的自包含 host launcher。

```bash
spx buildlauncher --path ./game
spx buildlauncher --path ./game -o ./bin/game
```

默认输出为 `./game/.builds/game`（Windows 自动加 `.exe`）。相对 `-o` 路径相对于当前目录解析。命令在目标目录内私有 staging 目录构建，验证成功后原子替换旧文件。构建失败不会破坏旧产物。输出不能覆盖项目源码、项目配置、module 元数据、选中的 bridge 源码或 pack 目录。

命令从当前 Go module 根目录读取 `gox.mod`，仅在文件不存在时读取 `gop.mod`。最后一个将 `.spx` 声明为项目类或工作类的 project 必须指定入口和 `pack`。

游戏目录中必须恰好有一个项目类文件。显式指定 `main.spx` 时，该文件必须存在。声明 `class -embed *.spx SpriteImpl` 后，其他 `.spx` 文件都是工作类文件。如果项目类使用 `*.spx`，工作类使用 `*.actor`，两个 `.spx` 文件就会造成入口冲突，即使其中一个名为 `main.spx`。

launcher 会打包选中的元数据文件、游戏目录顶层的项目类和工作类文件、`.xgo`、`.gop` 和 `.gox` 文件，以及 pack 目录下的所有文件。

bridge 使用当前 Go graph 选中的 spx module 构建，支持 module cache、main module 和 local replacement，不依赖本地 XGo driver。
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
