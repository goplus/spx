# SPDX-License-Identifier: Apache-2.0
"""Exercise a desktop host debugger against a C engine that loads a Go bridge."""
import contextlib
import json
import os
from pathlib import Path
import queue
import shlex
import socket
import subprocess
import sys
import tempfile
import threading
import time


class DAP:
    def __init__(self, reader, writer):
        self.reader = reader
        self.writer = writer
        self.seq = 0
        self.messages = queue.Queue()
        self.pending = []
        threading.Thread(target=self.read, daemon=True).start()

    def read(self):
        try:
            while True:
                headers = {}
                while (line := self.reader.readline().strip()):
                    key, value = line.split(b":", 1)
                    headers[key.lower()] = value.strip()
                if b"content-length" not in headers:
                    raise EOFError("debugger closed the DAP stream")
                self.messages.put(json.loads(self.reader.read(int(headers[b"content-length"]))))
        except Exception as exc:
            self.messages.put(exc)

    def send(self, command, **arguments):
        self.seq += 1
        data = json.dumps(dict(seq=self.seq, type="request", command=command,
                               arguments=arguments)).encode()
        self.writer.write(f"Content-Length: {len(data)}\r\n\r\n".encode() + data)
        self.writer.flush()
        return self.seq

    def wait(self, **match):
        def matches(msg):
            return all(msg.get(k) == v for k, v in match.items())

        for i, msg in enumerate(self.pending):
            if matches(msg):
                return self.pending.pop(i)
        end = time.monotonic() + 30
        while True:
            try:
                msg = self.messages.get(timeout=max(0, end - time.monotonic()))
            except queue.Empty as exc:
                raise TimeoutError(f"no {match}, recent messages: {self.pending[-5:]}") from exc
            if isinstance(msg, Exception):
                raise msg
            if msg.get("type") == "response" and not msg["success"]:
                raise RuntimeError(f"{msg['command']} failed: {msg.get('message')}")
            if matches(msg):
                return msg
            self.pending.append(msg)

    def request(self, command, **args):
        return self.wait(type="response", request_seq=self.send(command, **args)).get("body", {})


@contextlib.contextmanager
def child(*command, cwd, stderr=None):
    with subprocess.Popen(command, cwd=cwd, stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=stderr) as proc:
        try:
            yield proc
        finally:
            if proc.poll() is None:
                proc.kill()
            proc.wait(timeout=10)


def engine_output(host):
    output = queue.Queue()
    threading.Thread(target=lambda: output.put(host.stdout.readline()), daemon=True).start()
    try:
        line = output.get(timeout=15).strip()
    except queue.Empty:
        if sys.platform == "darwin":
            subprocess.run(["ps", "-o", "pid,ppid,state,command", "-p", str(host.pid)])
        raise
    return line


def expect_engine_output(host, expected):
    line = engine_output(host)
    assert line == expected, (line, expected, host.poll())


def check_session(dap, host, work, attach_args, bridge, line, exit_attached=False):
    dap.request("initialize", adapterID="spx-native", linesStartAt1=True, columnsStartAt1=True)
    attach = dap.send("attach", **attach_args)
    dap.wait(type="event", event="initialized")
    points = dap.request("setBreakpoints", source={"path": str(bridge)}, breakpoints=[{"line": line}])
    if attach_args.get("mode") == "remote":
        # Delve has loaded the bridge before accepting the session. GDB can
        # resolve a pending DLL breakpoint during configurationDone.
        assert points["breakpoints"][0]["verified"], points
    dap.request("configurationDone")
    dap.wait(type="response", request_seq=attach)
    entry = dap.wait(type="event", event="stopped")["body"]
    (work / "run").touch()
    dap.request("continue", threadId=entry["threadId"])
    stop = dap.wait(type="event", event="stopped")["body"]
    assert stop["reason"] == "breakpoint", stop
    threads = dap.request("threads")["threads"]
    assert stop.get("threadId", 0) > 0 and any(
        t["id"] == stop["threadId"] and "Dummy" not in t["name"] for t in threads
    ), (stop, threads)
    trace = dap.request("stackTrace", threadId=stop["threadId"])
    frame = trace["stackFrames"][0]
    assert frame["line"] == line and Path(frame["source"]["path"]).samefile(bridge), frame
    scopes = dap.request("scopes", frameId=frame["id"])["scopes"]
    values = {}
    for scope in scopes:
        if scope["name"].startswith("Locals") or scope.get("presentationHint") in ("arguments", "locals"):
            result = dap.request("variables", variablesReference=scope["variablesReference"])
            values.update((var["name"], var["value"]) for var in result["variables"])
    assert values["score"] == "17" and values["total"] == "31", values
    assert "bridge fixture" in values["label"], values
    if exit_attached:
        # Exercise normal game exit while the native debugger still owns the
        # breakpoint, including the supervisor's process wait on Linux.
        (work / "quit").touch()
        dap.request("continue", threadId=stop["threadId"])
        assert host.wait(timeout=10) == 0, host.returncode
    else:
        dap.request("disconnect", terminateDebuggee=False)
        expect_engine_output(host, b"returned from Go")


def check_failed_supervision(work, helper):
    address = work / "failure.sock"

    def launch(report, *game):
        return ["sh", "-c", f'exec 3{report}; exec "$@"', "test", helper, "--supervise", str(address), *game]

    # A failed exec closes the waiter's status pipe before it reports a PID.
    # If the launcher's PID channel is broken, the supervisor must reap its waiter.
    for command, message in [
        (launch(">&1", str(work / "missing-engine")), b"get engine PID"),
        (launch(">/dev/full", "/bin/sleep", "60"), b"write engine status"),
    ]:
        result = subprocess.run(command, cwd=work, capture_output=True, timeout=10)
        assert result.returncode == 1 and message in result.stderr, result
        assert not address.exists()

    # Lose the waiter after its PID handoff. The game receives Pdeathsig and
    # the supervisor reports the incomplete status instead of claiming success.
    command = launch(">&1", "sh", "-c", 'read gate; kill -KILL "$PPID"; exec sleep 60')
    with child(*command, cwd=work, stderr=subprocess.PIPE) as host:
        assert int(engine_output(host)) > 0
        _, error = host.communicate(input=b"go\n", timeout=10)
        assert host.returncode == 1 and b"get engine exit status" in error, (host.returncode, error)
    assert not address.exists()


def exercise(work, helper):
    fixtures = Path(__file__).resolve().parent / "testdata"
    bridge = fixtures / "bridge.go"
    line = next(n for n, text in enumerate(bridge.read_text().splitlines(), 1) if "return total" in text)
    goos, arch, goroot, compiler = subprocess.check_output(["go", "env", "GOOS", "GOARCH", "GOROOT", "CC"],
                                                           text=True).splitlines()
    suffix = {"windows": "dll", "linux": "so", "darwin": "dylib"}[goos]
    lib_name = f"gdspx-{goos}-{arch}.{suffix}"
    subprocess.run(["go", "build", "-gcflags=-N -l", "-ldflags=-w=false -compressdwarf=false",
                    "-buildmode=c-shared", "-o", lib_name, str(bridge)], cwd=work, check=True)
    cc = shlex.split(compiler, posix=goos != "windows")
    host_path = work / ("engine.exe" if goos == "windows" else "engine")
    subprocess.run([*cc, "-g0", str(fixtures / "host.c"), "-o", str(host_path),
                    *([] if goos == "windows" else ["-ldl"])], cwd=work, check=True)
    host_args = [str(host_path), "./" + lib_name]

    supervised = helper and goos == "linux"
    remote_attach = {"mode": "remote", "stopOnEntry": True}
    if supervised:
        # Supply the supervisor's PID-report descriptor and use its private
        # socket, as the CLI does when the editor isn't the engine's parent.
        address = work / "host.sock"
        host_args = ["sh", "-c", 'exec 3>&1; exec "$@"', "spx-test",
                     helper, "--supervise", str(address), *host_args]
    with child(*host_args, cwd=work) as host:
        if supervised:
            # The PID handoff and the engine's ready line can arrive in either order.
            startup = [engine_output(host), engine_output(host)]
            assert b"ready" in startup, startup
            startup.remove(b"ready")
            pid = int(startup[0])
            assert pid != host.pid and Path(f"/proc/{pid}/exe").samefile(host_path)
            # The supervisor accepts a second native session on the same game.
            for exit_attached in (False, True):
                with socket.socket(socket.AF_UNIX) as sock:
                    sock.connect(str(address))
                    with sock.makefile("rb") as reader, sock.makefile("wb") as writer:
                        check_session(DAP(reader, writer), host, work, remote_attach, bridge, line, exit_attached)
            return

        expect_engine_output(host, b"ready")
        if helper:
            command = [helper, str(host.pid)]
            args = remote_attach
        else:
            printer = Path(goroot, "src", "runtime", "runtime-gdb.py").as_posix()
            command = [os.environ.get("GDB", "gdb"), "-q", "-nx", "--interpreter=dap",
                       "-iex", "add-auto-load-safe-path " + printer, "-iex", "set debug dap-log-file dap.log"]
            args = {"pid": host.pid}
        with child(*command, cwd=work) as adapter:
            check_session(DAP(adapter.stdout, adapter.stdin), host, work, args, bridge, line)
            if helper:
                adapter.stdin.close()
                assert adapter.wait(timeout=10) == 0
            (work / "quit").touch()
            assert host.wait(timeout=10) == 0, host.returncode


if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as temp:
        work = Path(temp)
        try:
            helper = sys.argv[1] if len(sys.argv) > 1 else None
            exercise(work, helper)
            if helper and sys.platform == "linux":
                check_failed_supervision(work, helper)
        except Exception:
            log = work / "dap.log"
            if log.is_file():
                print(log.read_text(errors="replace")[-6000:], file=sys.stderr)
            raise
    print("Stopped in Go source and read a string argument and an integer local from the loaded bridge")
