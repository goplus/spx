#!/usr/bin/env python3

import argparse
import errno
import io
import json
import os
import subprocess
import threading
import time
from functools import partial
from http.server import SimpleHTTPRequestHandler, ThreadingHTTPServer


# Only the preview response gets the polling script. The published page stays
# ready to deploy, even while the preview is running.
RELOAD_SCRIPT = """
<script>
(() => {
    // Only the running tab follows a save. The lab enables Start once the
    // new engine is ready, which can take longer than one polling interval.
    const start = document.getElementById("startGameBtn");
    if (start && history.state?.spxRestart === %(pid)d) {
        const ready = new MutationObserver(() => {
            if (start.disabled) return;
            ready.disconnect();
            const {spxRestart, ...state} = history.state;
            history.replaceState(state, "");
            start.click();
        });
        ready.observe(start, {attributeFilter: ["disabled"]});
    }

    const error = document.createElement("pre");
    error.style.cssText = `position:fixed;inset:0 0 auto;max-height:50vh;overflow:auto;
        z-index:2147483647;margin:0;padding:1em;background:#421717;color:white;white-space:pre-wrap`;
    error.hidden = true;
    document.body.append(error);
    async function poll() {
        try {
            const response = await fetch("/.spx-reload", {cache: "no-store"});
            if (response.status === 404) return location.reload();
            const status = await response.json();
            if (status.pid !== %(pid)d) return location.reload();
            if (status.revision !== %(revision)d) {
                if (document.getElementById("stopGameBtn")?.disabled === false) {
                    history.replaceState({...history.state, spxRestart: status.pid}, "");
                }
                return location.reload();
            }
            error.hidden = !status.error;
            if (error.textContent !== status.error) error.textContent = status.error;
        } catch {
            // The preview may be restarting.
        }
        setTimeout(poll, 750);
    }
    poll();
})();
</script>
"""


def project_snapshot(since_ns=0):
    def fail(error):
        raise error  # os.walk otherwise treats unreadable directories as empty.

    files = {}
    for root, dirs, names in os.walk(".", onerror=fail):
        # Directory timestamps also catch deletes during the initial export.
        if since_ns and os.stat(root).st_mtime_ns >= since_ns:
            return None
        # PackProject excludes project and .git only in the first two levels.
        parts = os.path.normpath(root).split(os.sep, 1)
        watch_all = parts[0] == "assets"
        suffixes = (".spx",)
        if len(parts) == 1:
            ignored = {".git", "project"}
            if root == ".":
                # Only ispx knows which custom suffixes the framework declares.
                # Watch all root candidates except transient files skipped by PackProject.
                watch_all = "gox.mod" in names or "gop.mod" in names
                suffixes = (".spx", ".xgo", ".gop", ".gox")
                ignored.update({".temp", ".spx", ".gdspx_web_server.pid", "go.sum", "xgo_autogen.go"})
                names = [name for name in names if name not in ignored]
            dirs[:] = [d for d in dirs if d not in ignored]
        for name in names:
            if name.endswith(".import") or not (watch_all or name.endswith(suffixes)):
                continue
            path = os.path.join(root, name)
            try:
                stat = os.stat(path, follow_symlinks=False)
            except FileNotFoundError:
                continue  # An editor replaced a file during the walk.
            # Atomic saves and file sync tools can preserve both mtime and size.
            if since_ns and max(stat.st_mtime_ns, stat.st_ctime_ns) >= since_ns:
                return None
            files[path] = (stat.st_ino, stat.st_mtime_ns, stat.st_ctime_ns, stat.st_size)
    return files


class LiveReload:
    def __init__(self, cli, since_ns):
        self.cli = cli
        self.status = {"pid": os.getpid(), "revision": 0, "error": ""}
        threading.Thread(target=self.watch, args=(int(since_ns),), daemon=True).start()

    def snapshot(self, since_ns=0):
        try:
            return project_snapshot(since_ns)
        except OSError as exc:
            self.status = dict(self.status, error=str(exc))
            return None

    def watch(self, since_ns):
        # Two equal snapshots coalesce editor writes. Keep the pre-export
        # snapshot so edits made during a build trigger another export.
        baseline = previous = self.snapshot(since_ns)
        while True:
            time.sleep(0.4)
            current = self.snapshot()
            if current is None:
                baseline = None  # Retry after a complete, stable scan.
            elif current != baseline and current == previous:
                baseline = current
                self.export()
            previous = current

    def export(self):
        try:
            result = subprocess.run(
                [self.cli, "exportweb"], stdout=subprocess.PIPE, stderr=subprocess.STDOUT,
                env=dict(os.environ, SPX_WATCH_PID=str(os.getpid())),
            )
        except OSError as exc:
            self.status = dict(self.status, error=str(exc))
            return
        if result.returncode:
            error = result.stdout[-4096:].decode(errors="replace").strip()
            self.status = dict(self.status, error=error or "SPX export failed")
        else:
            self.status = dict(self.status, revision=self.status["revision"] + 1, error="")


class SPXRequestHandler(SimpleHTTPRequestHandler):
    def send_head(self):
        live = self.server.live
        path = self.path.partition("?")[0]
        if live and path == "/.spx-reload":
            return self.reply(json.dumps(live.status).encode(), "application/json")
        if live and path in ("/", "/index.html"):
            status = live.status
            try:
                with open(os.path.join(self.directory, "index.html"), "rb") as page:
                    html = page.read()
            except OSError:
                self.send_error(503, "Preview unavailable")
                return None
            before, body, after = html.partition(b"</body>")
            script = (RELOAD_SCRIPT % status).encode()
            return self.reply(before + script + body + after, "text/html")
        return super().send_head()

    def reply(self, data, content_type):
        self.send_response(200)
        self.send_header("Content-Type", content_type)
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        return io.BytesIO(data)

    def end_headers(self):
        self.send_header("Cross-Origin-Embedder-Policy", "require-corp")
        self.send_header("Cross-Origin-Opener-Policy", "same-origin")
        self.send_header("Cache-Control", "no-store, no-cache, must-revalidate")
        self.send_header("Pragma", "no-cache")
        self.send_header("Expires", "0")
        super().end_headers()

    def log_message(self, format, *args):
        # The CLI reports server lifecycle events.
        pass


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("-r", "--root", required=True)
    parser.add_argument("-p", "--port", required=True, type=int)
    parser.add_argument("--watch", nargs=2, metavar=("SPX", "SINCE_NS"))
    # Ownership tags are inspected by spx stopweb and make stop.
    parser.add_argument("--spx-project", required=True)
    parser.add_argument("--spx-worktree", required=True)
    args = parser.parse_args()

    handler = partial(SPXRequestHandler, directory=args.root)
    # SO_REUSEADDR allows a second listener on the same port on Windows.
    ThreadingHTTPServer.allow_reuse_address = os.name != "nt"
    try:
        server = ThreadingHTTPServer(("127.0.0.1", args.port or 8106), handler)
    except OSError as exc:
        if exc.errno != errno.EADDRINUSE:
            raise SystemExit(f"Could not start Web preview: {exc}") from exc
        if args.port:
            raise SystemExit(f"Port {args.port} is in use. Choose another --port or omit it.") from exc
        server = ThreadingHTTPServer(("127.0.0.1", 0), handler)
    with server:
        server.live = LiveReload(*args.watch) if args.watch else None
        print(server.server_port, flush=True)
        try:
            server.serve_forever()
        except KeyboardInterrupt:
            pass


if __name__ == "__main__":
    main()
