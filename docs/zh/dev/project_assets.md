# 项目资源

## 项目索引中的资源名与路径

打开项目时，SPX 会在资源根目录（通常是 `assets/`）查找 `index_pack.json`。该文件可以集中存放项目设置和 `sprites`、`sounds`、`fonts` 三类配置。[打包索引示例](../../../test/IndexPackMode/assets/index_pack.json)。

如果同时存在 `index.json` 和 `index_pack.json`，同名顶层字段以打包索引为准。角色和声音按名称查找，优先使用打包索引中的同名条目，找不到时读取各自目录下的 `index.json`。打包索引中的 `fonts` 字段定义整个字体目录清单，即使该字段为空也以它为准。只有缺少该字段时，SPX 才扫描 `assets/fonts/`。

XBuilder、sb2xbp 等项目生成工具须在创建角色、声音或字体族目录前校验名称。每个名称必须是一个非空的 POSIX 路径段。不能使用 `.`、`..`，也不能包含斜杠（`/`）或 NUL。允许空格和 Unicode。反斜杠和冒号在 POSIX 名称中是普通字符。例如，`"bgm": "主题曲"` 选用 `sounds/主题曲/index.json` 定义的声音，音频文件由该索引的 `path` 字段指定。

资源引用使用 `/`，相对于源配置所在的目录解析。打包条目沿用对应源配置的目录。例如，`assets/sprites/Hero/index.json` 和 `index_pack.json` 的 `sprites.Hero` 条目都可以用 `../../shared/image.png` 引用 `assets/shared/image.png`。旧项目若曾在 `.config` 中使用 `extasset`，迁移时应将共享文件移入 `assets/` 并更新引用。`/a/b`、`C:/a/b`、UNC 路径等绝对路径，`res://` 等 URI，以及指向素材根目录外的引用都会被拒绝。字体文件还须位于对应的字体族目录中。

旧代码若向 `PlaceTile` 或 `PlaceTiles` 传入 `../../tile.png` 等指向项目外的路径，可将图片移至 `assets/tiles/tile.png`，并改传 `tiles/tile.png`。原先调用 `ispx.ConfigureLegacyFilesystemRoots` 的 Go 宿主须改用 `ispx.ConfigureFilesystemRoots`，并将运行时资源放在项目根目录内。

### 不同平台如何读取资源

| 环境 | 资源位置和查找规则 |
| --- | --- |
| Linux、macOS 桌面 | 源项目从选定的 `assets/` 读取和列举文件。从生成的 `project/` 启动且本地没有 `assets/` 时，使用 `../assets/`。原生 POSIX 源索引可以引用名为 `res:image.png` 的文件。 |
| Windows 桌面 | 素材根的选择与其他桌面平台相同。项目配置统一用 `/`，运行时在访问磁盘时转换为 Windows 路径。磁盘文件名不能含冒号或反斜杠。 |
| Web 预览和导出（`ispx`） | 解释器从内存读取源码、class framework 声明和 JSON，Godot 从已挂载的项目文件读取图片和音频。造型路径 `res:image.png` 指向角色目录下的同名文件。 |
| Android、iOS | 移动端素材接口以 `assets` 为固定入口。Android 通过 AssetManager 读取应用素材，iOS 从应用包读取；导出的游戏还可通过下述 `packmode` 读取 Godot 资源。 |

桌面直接读取会解析符号链接并校验目标仍在素材根内。桌面解释器逐段拒绝符号链接。导出采用 `packmode` 时，引擎将相对资源路径映射为 `res://assets/…`（默认素材根），项目 JSON 里仍写相对路径。桌面文件名匹配遵循所在卷的规则，SPX 的 ZIP 读取器按条目名精确匹配，因此配置中的大小写应与文件一致。

### 含反斜杠的资源文件

在 Linux、macOS 的源项目和 Web 预览中，SPX 使用 POSIX 文件名读取素材。配置中的 `"path": "costume-\\_.png"` 指向磁盘上的 `costume-\_.png`。JSON 字符串用两个反斜杠表示一个反斜杠。`costume-%5C_.png` 和 `costume-/_.png` 分别表示含有字面文本 `%5C` 的文件和子目录中的文件。SPX 不会对路径进行 URL 解码。含有 `..\` 等可被其他平台解释为父目录的路径段会被拒绝。

Builder 预览直接调用 `runner.html` 的 `initGame(files)`。文件表的键使用项目内的原始路径，例如 `assets/sprites/TextEngine/costume-\_.png`，与索引中解析出的路径一致。更新文件内容时同步更新 `lastModified`，删除文件时从下一次传入的文件表中移除该键。此入口无需 ZIP 映射。升级时请同步更新 Web 引擎和编译 `ispx.wasm` 使用的 SPX Go 模块。

`spx runweb` 和 `spx exportweb` 打包时会给 `assets/` 下含反斜杠的文件分配编号，并将原名保存在 `game.zip` 的 `.spx-archive/paths.json`。Web 加载器在挂载到内存前恢复原名。项目根目录下的 `.spx-archive` 保留给该格式。普通项目无需映射表。

Windows 文件系统、桌面启动器归档和 Godot 的 `res://` 资源仍有路径限制。需要跨这些环境发布时，请避免在物理文件名中使用反斜杠或冒号，并确保同一目录下的文件名忽略大小写后仍然唯一。

## 静态 WebP 图片素材

SPX 在所有接受位图纹理的位置支持静态 WebP，包括背景、独立造型、动画序列帧以及图集源图片。普通序列帧可以混用 WebP、PNG 和 JPEG。

SPX 不会把动画 WebP 文件本身当成动画播放。动画时序和帧范围仍由 SPX 项目配置描述，素材使用多张静态图片或图集。

只把 PNG 或 JPEG 文件重命名为 `.webp` 并不会完成格式转换。图片应实际编码为 WebP，并让扩展名与文件内容保持一致；否则纹理加载器会将其报告为损坏文件。

像素画、清晰的透明边缘以及参与逐像素碰撞的造型，建议使用无损 WebP。只有照片类素材且允许少量颜色变化时，才建议使用有损 WebP。

WebP 可以减小项目和下载体积，但不会降低图片解码后的纹理内存。SPX 可能在角色初始化或注册动画时解码并缓存帧纹理，因此大规模序列帧应在实际 Web 环境和低端设备上验证加载时间。
