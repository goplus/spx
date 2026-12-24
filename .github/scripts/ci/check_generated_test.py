#!/usr/bin/env python3
"""Exercise the shared generated-file check in a temporary Git checkout."""

import os
from pathlib import Path
import shutil
import tempfile
import unittest

from test_support import run_command, write_executable


SCRIPT = Path(__file__).with_name("check_generated.sh")
SNAPSHOTS = (
    "pkg/ispx/internal/pkg/github.com/goplus/spx/v4/export.types",
    "pkg/ispx/internal/pkg/github.com/goplus/spx/v4/pkg/scratchcompat/export.types",
)
BINDING = "internal/gdengine/manager.gen.go"
CODEGEN = "-C internal/cmd/codegen run ."
GENERATE = "generate ./pkg/ispx"


class GeneratedFilesTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory(prefix="spx generated check ")
        self.addCleanup(temporary.cleanup)
        workdir = Path(temporary.name).resolve()
        self.root = workdir / "repo"
        self.script = self.root / ".github/scripts/ci/check_generated.sh"
        self.script.parent.mkdir(parents=True)
        shutil.copyfile(SCRIPT, self.script)
        for name in (*SNAPSHOTS, BINDING):
            path = self.root / name
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_text("committed\n")
        (self.root / ".gitignore").write_text("*.out\n")
        self.git("init", "-q")
        self.git("add", ".")
        self.git("-c", "user.name=CI", "-c", "user.email=ci@example.com", "-c", "commit.gpgsign=false",
                 "commit", "--no-verify", "-qm", "fixture")

        self.bin = workdir / "bin"
        self.bin.mkdir()
        self.trace = workdir / "go-calls"
        self.expected_calls = [f"{self.root}/godot_modules/spx {CODEGEN}", f"external-module {GENERATE}"]
        write_executable(self.bin / "go", '''#!/bin/sh
set -eu
echo "$SPX_MODULE_SRC $*" >> "$TRACE"
if [ "$1" = generate ]; then
    case "$CHANGE" in
        write) echo generated > "$TARGET" ;;
        delete) rm -- "$TARGET" ;;
    esac
fi
if [ "$*" = "$FAIL_COMMAND" ]; then exit 17; fi
''')

    def git(self, *args):
        return run_command(["git", *args], cwd=self.root, check=True)

    def run_check(self, *args, change="", target="", fail_command=""):
        self.trace.unlink(missing_ok=True)
        return run_command(["bash", str(self.script), *args], cwd=self.bin, env={
            "PATH": f"{self.bin}{os.pathsep}{os.environ['PATH']}", "TRACE": str(self.trace),
            "SPX_MODULE_SRC": "external-module", "CHANGE": change, "TARGET": target, "FAIL_COMMAND": fail_command,
        })

    def test_clean_checkout_runs_both_generators_in_order(self):
        result = self.run_check()
        self.assertEqual(result.returncode, 0, result.stderr + result.stdout)
        self.assertEqual(self.trace.read_text().splitlines(), self.expected_calls)

    def test_tracked_drift_fails_and_leaves_changes_for_review(self):
        for name in (*SNAPSHOTS, BINDING):
            with self.subTest(name=name):
                result = self.run_check(change="write", target=name)
                self.assertEqual(result.returncode, 1, result.stderr)
                self.assertIn(name, result.stdout)
                self.assertEqual((self.root / name).read_text(), "generated\n")
                self.git("restore", "--", name)
        self.assertEqual(self.run_check(change="delete", target=BINDING).returncode, 1)

    def test_untracked_files_anywhere_fail_unless_ignored(self):
        self.git("config", "status.showUntrackedFiles", "no")
        result = self.run_check(change="write", target="coverage.out")
        self.assertEqual(result.returncode, 0, result.stderr)
        (self.root / "new-output").mkdir()
        result = self.run_check(change="write", target="new-output/file.gen.go")
        self.assertEqual(result.returncode, 1)
        self.assertIn("?? new-output/file.gen.go", result.stderr)

    def test_staged_changes_are_reported(self):
        (self.root / BINDING).write_text("staged\n")
        self.git("add", BINDING)
        result = self.run_check()
        self.assertEqual(result.returncode, 1)
        self.assertIn(BINDING, result.stderr)
        self.assertIn("+staged", result.stdout)

    def test_generator_failure_stops_following_phases(self):
        for index, command in enumerate((CODEGEN, GENERATE), start=1):
            with self.subTest(command=command):
                result = self.run_check(fail_command=command)
                self.assertEqual(result.returncode, 17, result.stderr)
                self.assertEqual(self.trace.read_text().splitlines(), self.expected_calls[:index])

    def test_local_or_staged_snapshot_edits_are_preserved_before_generation(self):
        for name in SNAPSHOTS:
            for staged in (False, True):
                with self.subTest(name=name, staged=staged):
                    (self.root / name).write_text("local changes\n")
                    if staged:
                        self.git("add", name)
                    result = self.run_check()
                    self.assertEqual(result.returncode, 1)
                    self.assertIn(name, result.stderr)
                    self.assertFalse(self.trace.exists())
                    self.assertEqual((self.root / name).read_text(), "local changes\n")
                    self.assertEqual(self.git("show", f":{name}").stdout, "local changes\n" if staged else "committed\n")
                    self.git("restore", "--source=HEAD", "--staged", "--worktree", "--", name)

    def test_cannot_opt_out_of_snapshot_checks(self):
        result = self.run_check("--check-export-types", "false")
        self.assertEqual(result.returncode, 2)
        self.assertFalse(self.trace.exists())


if __name__ == "__main__":
    unittest.main()
