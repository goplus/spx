# 跨工作树共享引擎下载缓存

`make setup-web`、`make install WEB=1` 和 `spx runweb` 优先复用当前工作树中完整的 Web 运行时。需要重新导出引擎时，如果本地编辑器和模板 ZIP 都可用，就能离线完成这一步。只缺一项时只补这一项，保留另一项本地构建。

需要下载发布资源时，Web 环境准备流程只获取一次最新的锁定版本发布清单，供编辑器和模板共用。不同工作树各自获取清单，同时安装同一资源只下载一次。读取缓存时会按清单校验大小和 SHA-256，缓存损坏时自动重新下载。清单缺失或无效时停止下载。

启动器、`make setup` 和 `make download` 共用同一份缓存。执行 `make download` 下载本机运行时，执行 `make download PLATFORM=web` 下载 Web 模板。下载文件位于系统用户缓存目录下的 `spx/runtimebundle/release-assets/runtime/<版本>`，macOS 的用户缓存目录默认为 `~/Library/Caches`。各工作树的安装文件彼此独立。确认没有正在执行的安装或启动任务后，可删除不用的版本目录。

## 控制缓存复用

- 要隔离下载缓存，将 `SPX_RUNTIME_CACHE` 设为规范的绝对路径，例如 `SPX_RUNTIME_CACHE="$HOME/.cache/spx-test" make setup-web`。
- 执行 `SPX_PREPARE_FORCE_REFRESH=1 make setup-web` 可跳过缓存，重新下载并安装 Web 发布资源。GitHub Actions 默认启用强制刷新，设为 `0` 可开启复用。
- 显式指定的 `--asset-dir` 资源和本地构建产物都不会写入下载缓存。
