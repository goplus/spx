#!/usr/bin/env python3

import argparse
import errno
import os
from functools import partial
from http.server import SimpleHTTPRequestHandler, ThreadingHTTPServer


class SPXRequestHandler(SimpleHTTPRequestHandler):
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
        print(server.server_port, flush=True)
        try:
            server.serve_forever()
        except KeyboardInterrupt:
            pass


if __name__ == "__main__":
    main()
