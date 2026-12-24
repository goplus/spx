#!/usr/bin/env python3

import json
from pathlib import Path
import sys
import tempfile
import unittest

import plan
from test_support import REPO_ROOT, SCRIPTS, run_command

EXPECTED_TARGETS = {
    "web": [],
    "macos": [("darwin", "x64", "macos-15-intel", "macos-x86_64"),
              ("darwin", "arm64", "macos-15", "macos-arm64")],
    "windows": [("windows", "x64", "windows-latest", "windows-x86_64")],
    "linux": [("linux", "x64", "ubuntu-latest", "linux-x86_64")],
}
ALL_PLATFORMS = tuple(EXPECTED_TARGETS)
VALID_INPUTS = {
    "PATH": "",  # Plan validation must work without external tools.
    "OPERATION_INPUT": "dry-run", "CURRENT_REPOSITORY": "goplus/spx",
    "RELEASE_TAG_INPUT": "v4.0.0", "EXPECTED_RELEASE_TAG": "v4.0.0",
    "RELEASE_REPOSITORY": "goplus/spx", "PLATFORMS_INPUT": "all",
}


def run_plan(command, *, env=None, cwd=REPO_ROOT):
    return run_command([sys.executable, str(SCRIPTS / "release/plan.py"), command], cwd=cwd, env=env)


class ReleasePlanTest(unittest.TestCase):
    def assert_plan(self, output, platforms, prefix=""):
        contents = output.read_text()
        self.assertTrue(contents.startswith(prefix))
        values = dict(line.split("=", 1) for line in contents[len(prefix):].splitlines())
        self.assertEqual(json.loads(values["package_platforms"]), list(platforms))
        targets = json.loads(values["native_targets"])
        expected = [row for platform in platforms for row in EXPECTED_TARGETS[platform]]
        self.assertEqual([(t["platform"], t["arch"], t["runner"], t["runtime_target"]) for t in targets], expected)
        archives = [target["artifact_name"] + ".zip" for target in targets]
        self.assertEqual(archives, [f"spx-standalone-{platform}-{arch}.zip" for platform, arch, _, _ in expected])
        self.assertEqual(archives, [asset for p in platforms if p != "web" for asset in plan.PLATFORM_ASSETS[p]])
        if not targets:
            self.assertEqual(values["native_targets"], "[]")  # Caller skips the workflow before matrix expansion.

    def test_cli_requires_a_supported_command(self):
        for command in ("", "unknown", "platforms"):
            with self.subTest(command=command):
                result = run_plan(command)
                self.assertEqual(result.returncode, 2)
                self.assertIn("usage:", result.stderr)

    def test_release_input_validation(self):
        for operation, repository, tag, platforms in (
            ("dry-run", "someone/spx", "v4.0.0", ALL_PLATFORMS),
            ("publish-runtime", "goplus/spx", "v4.0.0", ()),
            ("publish-release", "goplus/spx", "v4.0.0", ALL_PLATFORMS),
            ("publish-release", "someone/spx", "v4.0.0", None),
            ("publish-runtime", "someone/spx", "v4.0.0", None),
            ("dry-run", "goplus/spx", "v4.0.1", None),
            ("dry-run", "goplus/spx", "", None),
            ("unknown", "goplus/spx", "v4.0.0", None),
            ("", "goplus/spx", "v4.0.0", None),
        ):
            with self.subTest(operation=operation, repository=repository, tag=tag), tempfile.TemporaryDirectory() as directory:
                output = Path(directory) / "output"
                output.write_text("existing=output\n")
                result = run_plan("inputs", env={
                    **VALID_INPUTS, "OPERATION_INPUT": operation, "CURRENT_REPOSITORY": repository,
                    "RELEASE_TAG_INPUT": tag, "GITHUB_OUTPUT": str(output),
                })
                if platforms is not None:
                    self.assertEqual(result.returncode, 0, result.stderr)
                    self.assert_plan(output, platforms, "existing=output\n")
                else:
                    self.assertNotEqual(result.returncode, 0)
                    self.assertEqual(output.read_text(), "existing=output\n")

    def test_release_and_development_runtime_policies(self):
        for command in ("runtime-policy", "dev-runtime-policy"):
            for state in ("ready", "missing", "incompatible", "unknown", ""):
                with self.subTest(command=command, state=state):
                    result = run_plan(command, env={
                        "RUNTIME_STATE": state, "RUNTIME_REASON": "runtime input identity changed",
                    })
                    succeeds = state == "ready" or (state == "missing" and command == "runtime-policy")
                    self.assertEqual(result.returncode == 0, succeeds, result.stderr)
                    if state == "incompatible":
                        self.assertIn("Runtime version bump required", result.stdout)
                        self.assertIn("make bump-release", result.stderr)
                    if state == "missing" and command == "dev-runtime-policy":
                        self.assertIn("Published runtime required", result.stdout)

    def test_ancestry_summary_distinguishes_reuse_candidate_and_failures(self):
        for state, ancestry, ref_commit, succeeds, message in (
            ("ready", "", "", True, "immutable runtime reuse"),
            ("missing", "ancestor", "b" * 40, True, "eligible for publication"),
            ("missing", "premerge", "b" * 40, True, "publication is blocked"),
            ("missing", "failure", "b" * 40, False, "verification failed"),
            ("missing", "ancestor", "", False, "incomplete identity outputs"),
        ):
            with self.subTest(state=state, ancestry=ancestry, complete=bool(ref_commit)), tempfile.TemporaryDirectory() as directory:
                summary = Path(directory) / "summary"
                result = run_plan("ancestry-summary", env={
                    "RUNTIME_STATE": state, "RUNTIME_REASON": "identity matches",
                    "ANCESTRY_STATUS": ancestry, "GODOT_COMMIT": "a" * 40,
                    "GODOT_REPOSITORY": "https://github.com/goplus/godot.git",
                    "GODOT_REF": "canonical", "GODOT_REF_COMMIT": ref_commit,
                    "OPERATION_INPUT": "dry-run", "GITHUB_STEP_SUMMARY": str(summary),
                })
                self.assertEqual(result.returncode == 0, succeeds, result.stderr)
                self.assertIn(message, summary.read_text())

    def test_release_platform_selection_preserves_output_order_and_validation(self):
        cases = (
            ("dry-run", "all", ALL_PLATFORMS),
            ("dry-run", "web", ("web",)),
            ("dry-run", "web,macos", ("web", "macos")),
            ("dry-run", " WINDOWS , web ", ("web", "windows")),
            ("dry-run", " WEB , Linux ", ("web", "linux")),
            ("dry-run", "linux,macos,web", ("web", "macos", "linux")),
            ("dry-run", "windows,web,macos", ("web", "macos", "windows")),
            ("dry-run", "web,linux,windows", ("web", "windows", "linux")),
            ("dry-run", "linux,windows,macos,web", ALL_PLATFORMS),
            ("dry-run", "linux", "include web in platforms"),
            ("dry-run", "web,web", "Duplicate platform: web"),
            ("dry-run", "other", "Unsupported platform: other"),
            ("dry-run", "web,macos,darwin", "Unsupported platform: darwin"),
            ("dry-run", "", "Platforms must not be empty"),
            *(("dry-run", platforms, "Platforms must not contain empty values")
              for platforms in (",", ",web", "web,,linux", "web,", "web, ,linux")),
            ("publish-release", "all", ALL_PLATFORMS),
            ("publish-release", "web", "Publishing requires platforms=all"),
            ("publish-release", "web,macos,windows,linux", "Publishing requires platforms=all"),
            ("publish-runtime", "invalid,invalid", ()),
        )
        for operation, platforms, expected in cases:
            with self.subTest(operation=operation, platforms=platforms), tempfile.TemporaryDirectory() as directory:
                output = Path(directory) / "output"
                result = run_plan("inputs", env={
                    **VALID_INPUTS, "OPERATION_INPUT": operation, "PLATFORMS_INPUT": platforms,
                    "GITHUB_OUTPUT": str(output),
                })
                if isinstance(expected, str):
                    self.assertNotEqual(result.returncode, 0)
                    self.assertIn(expected, result.stderr)
                    self.assertFalse(output.exists())
                else:
                    self.assertEqual(result.returncode, 0, result.stderr)
                    self.assert_plan(output, expected)

    def test_dev_target_validation(self):
        cases = (
            ("goplus/spx", "refs/heads/dev", "", True),
            ("goplus/spx", "refs/heads/dev", "v4.0.1", True),
            ("someone/spx", "refs/heads/dev", "", False),
            ("goplus/spx", "refs/heads/release/v4.0.0", "", False),
            ("goplus/spx", "refs/heads/dev", "v4.0.0", False),
        )
        for repository, ref, release_tag, succeeds in cases:
            with self.subTest(repository=repository, ref=ref, release_tag=release_tag):
                env = {
                    "PATH": "", "CURRENT_REF": ref,
                    "CURRENT_REPOSITORY": repository, "RELEASE_TAG_INPUT": release_tag,
                }
                if release_tag:
                    env["DEFAULT_RELEASE_TAG"] = "v4.0.1"
                completed = run_plan("dev-target", env=env)
                self.assertEqual(completed.returncode == 0, succeeds, completed.stderr)


if __name__ == "__main__":
    unittest.main()
