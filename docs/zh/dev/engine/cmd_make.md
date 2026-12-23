# SPX 构建命令指南

仓库根目录的 `Makefile` 是稳定、面向使用者的构建入口。它会按需构建并调用仓库内的 `./.bin/buildctl`，日常开发应从 `make` 命令开始。

`buildctl` 是 Makefile、CI 和构建系统调试使用的底层编排入口。本文保留它的维护者用法，但不把它作为普通使用者的主流程。

## 快速开始

安装 CLI 和桌面运行时，然后运行示例。首次 Web 预览会按需补齐缺失的组件。

```sh
make install
make list-demos
make run DEMO_INDEX=2
make runweb DEMO_INDEX=2
make stop
```

要一次准备好桌面和 Web 环境，运行 `make install WEB=1 MODE=normal`。只需 Web 环境时，运行 `make setup-web MODE=normal`。

修改引擎或 SPX 模块时，从源码构建完整开发环境。

```sh
GODOT_SRC=/absolute/path/to/godot make dev MODE=normal
```

使用 `make help` 查看常用命令，使用 `make help-advanced` 查看完整列表。查看帮助无需安装 Go。Make 会在需要时自动构建本地的 `buildctl`。

## 主要命令

| 命令 | 说明 |
| --- | --- |
| `make install` | 增量更新 CLI 和桌面运行时，将当前工作树注册到共用的 `spx` 命令。 |
| `make install WEB=1 MODE=...` | 同时准备指定模式的 Web 引擎、WASM 解释器和浏览器文件。 |
| `make setup` | 准备已发布的本机编辑器和桌面运行时。 |
| `make setup-web MODE=...` | 仅准备指定模式的 Web 环境。 |
| `make build-wasm` | 重新编译 Web 解释器并更新浏览器文件。 |
| `make dev MODE=...` | 从源码[增量构建](incremental_build.md)本地开发环境。使用 `FORCE=1` 重新执行所有步骤。 |
| `make doctor` | 检查构建配置，显示选定的 CLI。 |
| `make download` | 下载本机运行时。指定 `PLATFORM=web`、`PLATFORM=android` 或 `PLATFORM=ios` 时，改为下载对应平台的模板。 |
| `make build-editor` | 从源码构建本机 editor。 |
| `make build-desktop` | 从源码构建本机 desktop template 和 runtime pack。 |
| `make build-web MODE=...` | 从源码构建 Web template 和匹配的 runtime。 |
| `make build-android` | 从源码构建 Android template。 |
| `make build-ios` | 从源码构建 iOS template。 |

预编译并锁定的资产能够满足需求时，使用 `setup` 和 `setup-web`。修改 Godot、`godot_modules/spx`、生成的 bindings 或平台构建行为时，使用 `dev` 或某个专用的 `build-*` 目标。

## 构建参数

| 参数 | 默认值 | 使用范围 |
| --- | --- | --- |
| `GODOT_SRC` | `./godot` | `dev` 和引擎 `build-*` 目标使用的 Godot 源码 checkout。 |
| `SPX_MODULE_SRC` | `./godot_modules/spx` | 引擎构建和 `make generate` 使用的外置 SPX Godot 模块。 |
| `WEB` | `0` | 设为 `1` 时，`make install` 会同时准备 Web 环境。 |
| `MODE` | `normal` | 选择安装、环境准备、构建和导出时使用的 Web 模式。 |
| `FORCE` | 未设置 | 设为 `1` 时，重新执行选中的安装步骤，复用本地引擎资源。 |
| `SPX_PREPARE_FORCE_REFRESH` | 本地关闭，GitHub Actions 开启 | 设为 `1` 时，强制刷新已发布的资源。 |
| `WEB_LINK_OPTIMIZE` | 未设置，继承 module profile | `build-web` 和 `dev` 的 Web 链接覆盖项；设为 `1` 开启完整链接优化，设为 `0` 使用快速链接。 |
| `BROTLI` | 关闭 | `make build-wasm BROTLI=1` 还会压缩 `ispx.wasm` 和已安装的 `normal` 版 Web 引擎。缺少引擎时先运行 `make setup-web`。 |
| `DEMO_INDEX` | `3` | demo 命令选择的 tutorial 索引。 |
| `SPX_BIN` | 当前工作树的 `.spx/bin` | 自定义安装目录，须使用绝对路径。 |
| `PORT` | 自动选择 | 为 `make runweb` 指定固定端口，范围为 1–65535。 |

`MODE` 可选 `normal`、`minigame` 和 `miniprogram`。准备环境、构建和导出时应使用同一模式。浏览器预览使用 `normal`。

Web 模板按模式分别保存到选定的 SPX 安装目录。无论下载还是从源码构建，导出时生成的
Godot 项目都直接引用对应的 ZIP，不改动用户级 Godot Web 模板。

`GODOT_SRC` 和 `SPX_MODULE_SRC` 都支持绝对路径或相对路径；相对路径从 SPX 仓库根目录解析。使用仓库外的 Godot checkout 时，建议为 `GODOT_SRC` 传绝对路径。通常应保持 `SPX_MODULE_SRC` 的默认值，让仓库自有的外置模块及其构建 profile 成为唯一模块来源。

只准备预编译资产的命令不需要 `GODOT_SRC`；只有从源码编译引擎目标时才会使用它。

## 版本和 profile 来源

当前 SPX 版本的唯一来源是 `internal/release/current_spx_version.go`，当前 runtime 的唯一来源是 `internal/release/runtime.lock.json`；runtime tag 统一按 `runtime-v<runtime_version>` 推导，不再独立保存。项目 scaffold 会自动渲染 current SPX 版本，atomic runtime definition 则由不可变 lock snapshot 自动派生。

Godot、`godot_modules/spx`、toolchain 或 runtime pack 输出变化时，使用 `make bump-release SPX_VERSION=v4.x.y RUNTIME_VERSION=x.y.z`；仅 ABI 变化时才额外传 `RUNTIME_ABI=N`。该命令刻意要求新的 runtime version；SPX-only release 复用公开 runtime 属于另一条必须校验 provenance 的发布决策。

本地 `buildctl` 会从这份 lock 读取全部锁定工具版本，并把锁定的 Go toolchain 传给子构建脚本；SPX CI 也统一从同一位置安装 Go 和 XGo，workflow 不再另设版本默认值。NDK 安装器所需的 `r23c` 一类别名只是由完整 revision 校验得到的适配值，未知映射会直接失败，不能反过来成为版本来源。Godot 的 SCons 功能参数使用另一份唯一来源：`godot_modules/spx/spx_scons_profile.json`。共享的引擎功能开关应在该 profile 中修改，不要在 Makefile 或各平台 CI workflow 中重复配置。

Godot 引擎制品与 SPX runtime pack 使用不同的构建身份：

- Godot 引擎制品由锁定的 Godot commit、`godot_modules/spx` tree（包含 SCons profile）、引擎工具链和平台动态参数决定。修改 `buildctl`、release 元数据或文档不会让 Godot 编译缓存失效。
- `spx-runtime-assets.zip` 由 `spx exportpack` 根据项目资源和导出逻辑生成；仅修改 Go 游戏逻辑不会让它失效。详见[发布输入边界](release.md#发布版本与完整性边界)。

当前 runtime tag 原子地发布这两类资产，因此任一类产物发生变化都应提升 `runtime_version`；不过未变化的 Godot 引擎输入仍会命中独立的编译缓存，不会因为版本号或 release 编排变化而整套重编。

## 常用流程

### 多个工作树共用一个 `spx` 命令

在每个工作树中执行 `make install`。各工作树的 CLI 和运行时分别保存在自己的 `.spx/bin` 中。
首次安装会在 Go 的 `GOBIN` 目录中创建共用的 `spx` 启动器，后续安装复用它。
若未设置 `GOBIN`，则使用首个 `GOPATH` 下的 `bin` 目录。请将该目录放在 `PATH` 最前面。

```sh
make install
spx which
spx doctor
```

启动器按以下顺序选择安装目录。

1. `SPX_BIN` 指定的绝对路径。
2. 目标项目所在的 SPX 工作树。
3. 当前目录所在的 SPX 工作树。
4. 默认工作树，初始为第一个完成注册的工作树。

要切换默认工作树，可在已注册的工作树中执行 `spx use`，或在其他目录执行 `spx use /path/to/spx`。
`spx which` 显示实际调用的 CLI 路径，`spx doctor` 检查运行时文件。
只检查标准 Web 环境时可用 `spx doctor --mode normal`。

`make install-global` 将独立 CLI 安装到 Go 的 bin 目录。它忽略 `SPX_BIN`，也不会覆盖已有的启动器。
如果该位置已有独立安装的 `spx`，`make install` 会提示并保留原文件。
如需改用启动器，先移走独立 CLI，再在各工作树中重新执行 `make install`。
即使注册失败，仍可使用 Make 目标或直接运行 `./.spx/bin/spx`。

修改 CLI 或原生桥接库后，再次执行 `make install` 即可增量更新。加上 `WEB=1` 可同时更新 Web 组件。
`make install WEB=1 FORCE=1` 会重新执行安装步骤，并复用本地已有的编辑器和模板重新导出 Web 资源。
需要重新获取已发布的 Web 资源时，执行 `SPX_PREPARE_FORCE_REFRESH=1 make setup-web`。

`./.bin/buildctl env bin-dir` 显示安装目录，`make clean-assets` 清理其中的 SPX 产物。
自定义 `SPX_BIN` 时，同一工作树内保持一致，不同工作树各用独立路径。

### Web 开发

Web 预览需要 Python 3。在仓库根目录执行以下命令即可预览 Hello 示例。

```sh
spx runweb tutorial/00-Hello
spx stopweb tutorial/00-Hello
```

在游戏目录中直接执行 `spx runweb` 即可。已有预览时会复用该项目的服务。
新预览优先使用 8106，端口被占用时自动选择空闲端口。
用 `spx runweb --port 8107` 或 `make runweb PORT=8107` 可指定固定端口，被占用时会报错。
给 `spx runweb` 加上 `--no-browser` 可打印预览地址，跳过自动打开浏览器的步骤。

在游戏目录中执行 `spx stopweb` 可停止该项目的预览。`make stop` 停止当前工作树的预览，
`make stop-all` 停止所有工作树的 SPX 预览。

标准 Web 引擎或解释器缺失、不完整时，`spx runweb` 会在选中工作树的 `.spx/bin` 中按需补齐，仓库外的游戏也能使用。
自动补装会跳过其他工作树和自定义安装目录。使用自定义 `SPX_BIN` 时，保留该设置并执行 `make install WEB=1`。
只需更新解释器和浏览器文件时，执行 `make build-wasm`。

本地和普通 CI 继承 `godot_modules/spx/spx_scons_profile.json` 中的 `web_link_optimize=no`，默认快速链接。测量包体积、加载速度或运行性能时，开启完整优化：

```sh
make build-web MODE=normal
make build-web MODE=normal WEB_LINK_OPTIMIZE=1
# 完整本地开发栈也支持：make dev MODE=normal WEB_LINK_OPTIMIZE=1
```

快速链接保留 C/C++ 编译优化，最终链接使用 `-O1` 跳过 Binaryen 优化和 JS/Wasm 压缩，产物可能更大、运行更慢。切换优化设置只需重新链接，可复用对象文件；输出位置相同。

直接使用 `buildctl build web` 或 `buildctl build dev` 时，可用 `--web-link-optimize` 开启、`--web-link-optimize=false` 关闭；未设置则继承 profile，显式设置优先。

发布及 dry-run 工作流在 profile 之后覆盖 `web_link_optimize=yes`，保留完整优化。

`symbol_lists/...` 日志后的 `- ok` 表示符号缓存已生成，之后的停顿通常发生在链接或 WASM 优化阶段。运行 `EMPROFILE=2 make build-web WEB_LINK_OPTIMIZE=1` 可查看 `link`、`wasm_opt` 等阶段耗时。

### 引擎和模块开发

```sh
GODOT_SRC=/absolute/path/to/godot \
SPX_MODULE_SRC=./godot_modules/spx \
make dev MODE=normal
```

需要重建编辑器时，`make dev` 首先以 `tests=yes` 构建本机 editor，再以 headless 模式运行 `*SPX*` 筛选出的 Godot SPX 模块测试。测试失败或没有注册 SPX 测试时，流程立即停止，不会继续构建 runtime pack、Web 资产或安装工具。

如果只需要构建某个平台，可将 `dev` 换成 `build-editor`、`build-desktop`、`build-web MODE=...`、`build-android` 或 `build-ios`。

在 Linux 和 Windows 上，Godot 的发布预设直接指向所选安装目录中的桌面引擎。已有项目执行一次 `spx editor` 即可更新预设。以后重新构建桌面引擎时，预设会继续使用该路径下的新文件。

`make build-editor`、`make build-android` 和 `make build-ios` 只构建对应引擎目标，不安装 SPX CLI，也不下载已有运行时。需要安装 CLI 时运行 `make install`；需要完整构建并安装时运行 `make dev`。

`make dev` 和 `make build-editor` 会在本机 editor 构建时自动生成 `GODOT_SRC/compile_commands.json`，包含 Godot 和 `SPX_MODULE_SRC` 外置模块的实际编译参数。后续 desktop、Web 和移动端 template 构建不会覆盖这份本机编译数据库。新增源文件或调整构建参数后，重新运行其中一个命令即可更新。

VS Code 的 Microsoft C/C++ 扩展可通过 `.vscode/settings.json` 使用它，实现跨仓库跳转定义。默认 `GODOT_SRC=./godot` 时配置如下；使用外部 Godot checkout 时，将路径替换为实际的绝对路径，例如 `/absolute/path/to/godot/compile_commands.json`：

```json
{
  "C_Cpp.default.compileCommands": [
    "${workspaceFolder}/godot/compile_commands.json"
  ]
}
```

## 直接使用 buildctl

直接调用 `buildctl` 主要用于 CI、构建系统维护和编排层调试。手动调用前先构建缓存的可执行文件：

```sh
make buildctl

./.bin/buildctl install
./.bin/buildctl install --web normal --force
./.bin/buildctl setup host --published-runtime
./.bin/buildctl setup web --mode normal
./.bin/buildctl setup full --mode normal
./.bin/buildctl doctor

./.bin/buildctl build dev --mode normal
./.bin/buildctl build editor
./.bin/buildctl build desktop
./.bin/buildctl build web --mode normal
./.bin/buildctl build android
./.bin/buildctl build ios
```

`buildctl install` 和 `make install` 都会将当前工作树注册到共用启动器。
使用 `buildctl install --global` 或 `make install-global` 安装独立 CLI。
`make setup` 选择已发布并经 manifest 校验的 runtime pack。

## 运行和导出命令

```sh
make list-demos
make editor DEMO_INDEX=2
make run DEMO_INDEX=2
make runnative DEMO_INDEX=2
make rune DEMO_INDEX=2
make runweb DEMO_INDEX=2 PORT=8106

make export-pack
make export-web MODE=normal
make install-apk APK_PROJECT_DIR=tutorial/00-Hello
make stop
```

## 生成和维护

`make generate` 会重新生成 native/Web bindings、runtime 注册代码并执行格式化。它会读写 `SPX_MODULE_SRC` 指定的外置模块；不要直接修改生成文件。

```sh
make generate
make format
```

`make clean-projects` 和 `make clean-assets` 会删除生成或安装的数据，执行前请检查各目标的清理范围。
