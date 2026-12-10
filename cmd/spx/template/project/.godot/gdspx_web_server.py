#!/usr/bin/env python3

import argparse
import contextlib
import os
import socket
import subprocess
import sys
from functools import partial
from http.server import SimpleHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path


DEFAULT_PORT = 8060
DEFAULT_HOST = "127.0.0.1"

CROSS_ORIGIN_HEADERS = {
    "Cross-Origin-Embedder-Policy": "require-corp",
    "Cross-Origin-Opener-Policy": "same-origin",
}

NO_CACHE_HEADERS = {
    "Cache-Control": "no-store, no-cache, must-revalidate",
    "Pragma": "no-cache",
    "Expires": "0",
}


class DualStackServer(ThreadingHTTPServer):
    daemon_threads = True

    def server_bind(self):
        # Allow one server socket to accept IPv4 and IPv6 connections where supported.
        with contextlib.suppress(Exception):
            self.socket.setsockopt(socket.IPPROTO_IPV6, socket.IPV6_V6ONLY, 0)
        return super().server_bind()


class SPXRequestHandler(SimpleHTTPRequestHandler):
    def end_headers(self):
        for name, value in CROSS_ORIGIN_HEADERS.items():
            self.send_header(name, value)
        for name, value in NO_CACHE_HEADERS.items():
            self.send_header(name, value)
        super().end_headers()

    def log_message(self, format, *args):
        # Keep CLI output quiet; spx reports server lifecycle messages itself.
        pass


def open_in_browser(url):
    if sys.platform == "win32":
        os.startfile(url)
        return

    opener = "open" if sys.platform == "darwin" else "xdg-open"
    subprocess.call([opener, url])


def serve_url(host, port):
    if host in {"", "0.0.0.0", "::"}:
        host = DEFAULT_HOST
    if ":" in host and not host.startswith("["):
        host = f"[{host}]"
    return f"http://{host}:{port}"


def serve(root, host, port, open_browser):
    url = serve_url(host, port)
    handler = partial(SPXRequestHandler, directory=str(root))

    with DualStackServer((host, port), handler) as httpd:
        print(f"Serving {root} at: {url}")
        if open_browser:
            print(f"Opening the served URL in the default browser: {url}")
            open_in_browser(url)

        try:
            httpd.serve_forever()
        except KeyboardInterrupt:
            print("\nKeyboard interrupt received, stopping server.")


def resolve_root(script_dir, root):
    if root.is_absolute():
        return root
    return script_dir / root


def parse_args():
    parser = argparse.ArgumentParser()
    parser.add_argument("--host", help="address to listen on", default=DEFAULT_HOST)
    parser.add_argument("-p", "--port", help="port to listen on", default=DEFAULT_PORT, type=int)
    parser.add_argument("-r", "--root", help="path to serve as root", default=".", type=Path)

    browser_parser = parser.add_mutually_exclusive_group(required=False)
    browser_parser.add_argument(
        "-n",
        "--no-browser",
        help="do not open the default web browser automatically",
        dest="browser",
        action="store_false",
    )
    parser.set_defaults(browser=True)
    return parser.parse_args()


def main():
    args = parse_args()
    script_dir = Path(__file__).resolve().parent
    root = resolve_root(script_dir, args.root).resolve()
    serve(root, args.host, args.port, args.browser)


if __name__ == "__main__":
    main()
