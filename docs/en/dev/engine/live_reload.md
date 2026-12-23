# Live reload for Web previews

Run `make install` in the checkout, then start a preview with `spx runweb --watch`. The default worktree installation prepares missing Web assets on the first preview.

```sh
spx runweb tutorial/00-Hello --watch
```

Use `make runweb DEMO_INDEX=2 WATCH=1` to launch the same demo from the checkout. For a fixed port or a headless session, add `--port 8107` or `--no-browser` to the CLI command.

Save a `.spx` file or add, edit, or remove a file under `assets/`. The background preview waits for edits to settle, then runs `spx exportweb` using the same installation. After a successful export, the page reloads. A running game starts over when the engine is ready. A stopped game stays stopped. The exported HTML stays ready for deployment.

If an export fails, the browser displays the error over the previous game. Fix the file and save again. Generated files under `project/`, `.temp/`, `.spx/`, and `*.import` files are ignored.

Run `spx stopweb tutorial/00-Hello` to stop both the preview and the watcher. To continue with a plain preview, run `spx runweb tutorial/00-Hello` without `--watch`.
