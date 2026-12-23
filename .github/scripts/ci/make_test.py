#!/usr/bin/env python3

from pathlib import Path
import re
import shutil
import tempfile
import unittest

from test_support import REPO_ROOT, run_command, write_executable


class MakeTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        shutil.copy(REPO_ROOT / "Makefile", self.root)
        for directory in ("cmd/internal", "internal/release", ".bin"):
            (self.root / directory).mkdir(parents=True)
        for path in ("go.mod", "internal/release/runtime.lock.json", "cmd/internal/macos_go_toolchain.sh"):
            (self.root / path).touch()
        write_executable(self.root / ".bin/buildctl", '#!/bin/sh\necho "$@"\n')

    def make(self, *args, **env):
        defaults = dict(PLATFORM="", MODE="", WEB="0", FORCE="", BROTLI="", MOVIE="false",
                        WEB_LINK_OPTIMIZE="", PORT="", DEMO_INDEX="3")
        return run_command(["make", "-s", *args], cwd=self.root, env=defaults | env)

    def test_help_needs_no_toolchain(self):
        (self.root / "awk").symlink_to(shutil.which("awk"))
        (self.root / "make").symlink_to(shutil.which("make"))
        common = self.make(PATH=str(self.root))
        self.assertEqual(common.returncode, 0, common.stderr)
        self.assertEqual(common.stderr, "")
        self.assertEqual(common.stdout, self.make("help", PATH=str(self.root)).stdout)
        commands = r"^  make ([a-z-]+) "
        self.assertEqual(re.findall(commands, common.stdout, re.M), [
            "install", "setup", "setup-web", "dev", "doctor",
            "list-demos", "run", "runweb", "stop", "help-advanced",
        ])
        self.assertNotIn("Cleanup", common.stdout)
        full = self.make("help-advanced", PATH=str(self.root))
        self.assertEqual(full.returncode, 0, full.stderr)
        self.assertEqual(full.stderr, "")
        listed = re.findall(commands, full.stdout, re.M)
        database = self.make("-np", "help", PATH=str(self.root))
        self.assertEqual(database.returncode, 0, database.stderr)
        phony = next(line for line in database.stdout.splitlines() if line.startswith(".PHONY:"))
        self.assertCountEqual(listed, phony.split()[1:])
        self.assertEqual(len(listed), len(set(listed)))
        self.assertIn("stop-all", listed)
        self.assertFalse({"link", "download-engine", "build-wasm-opt"}.intersection(listed))

    def test_dispatch(self):
        cases = {
            "download": "engine download --runtime",
            "download PLATFORM=ios": "engine download --platform ios",
            "download PLATFORM=web MODE=minigame": "engine download --platform web --mode minigame",
            "build-wasm": "runtime build-wasm",
            "build-wasm BROTLI=0": "runtime build-wasm --opt=0",
            "build-wasm BROTLI=1": "runtime build-wasm --opt=1",
            "install": "install",
            "install WEB=yes MODE=miniprogram": "install --web=miniprogram",
            "install WEB=1 FORCE=1": "install --web=normal --force=1",
            "install-global": "install --global",
            "install-global WEB=1 MODE=minigame FORCE=0": "install --global --web=minigame --force=0",
            "setup-web MODE=minigame": "setup web --mode minigame",
            "dev MODE=normal": "build dev --mode normal",
            "stop": "workflow stop-web",
            "stop-all": "workflow stop-web --all",
            "build-web WEB_LINK_OPTIMIZE=0": "build web --mode normal --web-link-optimize=0",
        }
        for target in ("editor", "desktop", "android", "ios"):
            cases[f"build-{target}"] = f"build {target}"
        for mode in ("run", "runnative", "rune", "editor"):
            cases[f"{mode} DEMO_INDEX=2"] = f"workflow run-demo --demo-index 2 --mode {mode} --movie false"
        for command, expected in cases.items():
            with self.subTest(command):
                result = self.make(*command.split())
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertEqual(result.stdout.strip(), expected)

    def test_web_preview_port(self):
        result = self.make("runweb", "DEMO_INDEX=2", "PORT=8123")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("workflow run-demo --demo-index 2 --mode web --port 8123", result.stdout)

    def test_release_requires_both_versions(self):
        for spx, runtime in [("", "4.0.5"), ("v4.0.5", "")]:
            result = self.make("bump-release", f"SPX_VERSION={spx}", f"RUNTIME_VERSION={runtime}")
            self.assertNotEqual(result.returncode, 0)
            self.assertIn("Usage: make bump-release", result.stderr)

    def test_invalid_web_fails_before_install(self):
        for value in ("", "%", "1 invalid"):
            result = self.make("install", "WEB=" + value)
            self.assertNotEqual(result.returncode, 0)
            self.assertIn("invalid WEB", result.stderr)
            self.assertEqual(result.stdout, "")


if __name__ == "__main__":
    unittest.main()
