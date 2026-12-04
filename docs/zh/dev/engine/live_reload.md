# Web 预览自动刷新

在工作树中执行 `make install` 后，用 `spx runweb --watch` 启动预览。默认安装会在首次预览时补齐缺失的 Web 资源。

```sh
spx runweb tutorial/00-Hello --watch
```

在仓库根目录执行 `make runweb DEMO_INDEX=2 WATCH=1` 也能预览同一示例。需要固定端口时，给 `spx runweb` 加上 `--port 8107`。只想获取网址时，加上 `--no-browser`。

预览服务会监听 `.spx` 文件、`assets/` 下的文件，以及项目根目录的 `.xgo`、`.gop` 和 `.gox` 文件。如果根目录包含 `gox.mod` 或 `gop.mod`，预览服务还会监听根目录中所有参与导出的文件，以便修改自定义后缀的类文件时也能自动刷新。

文件发生变化后，后台预览服务会等待连续写入结束，再用同一套 spx 工具执行 `spx exportweb`。导出成功后浏览器会刷新页面。正在运行的游戏会在引擎就绪后从头运行，已停止的游戏则保持停止。刷新脚本只出现在预览响应中，导出的 HTML 可以直接发布。

导出失败时，浏览器会在原有游戏画面上显示错误。修正文件并再次保存即可重试。预览服务会忽略 `project/`、`.temp/`、`.spx/` 中的生成文件和 `*.import` 文件。

执行 `spx stopweb tutorial/00-Hello` 同时停止预览和文件监听。执行 `spx runweb tutorial/00-Hello` 即可切回普通预览。
