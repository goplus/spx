#!/usr/bin/env python3

import itertools
import json
from pathlib import Path
import sys
import tempfile
import unittest

import plan
from test_support import REPO_ROOT, SCRIPTS, run_command

VALID_INPUTS = {
    "OPERATION_INPUT": "dry-run", "CURRENT_REPOSITORY": "goplus/spx",
    "RELEASE_TAG_INPUT": "v4.0.0", "EXPECTED_RELEASE_TAG": "v4.0.0",
    "RELEASE_REPOSITORY": "goplus/spx", "PLATFORMS_INPUT": "all",
}


def run_plan(command, *, env=None, cwd=REPO_ROOT):
    return run_command([sys.executable, str(SCRIPTS / "release/plan.py"), command], cwd=cwd, env=env)


class ReleasePlanTest(unittest.TestCase):
    def test_cli_requires_a_supported_command(self):
        for command in ("", "unknown", "platforms"):
            with self.subTest(command=command):
                result = run_plan(command)
                self.assertEqual(result.returncode, 2)
                self.assertIn("usage:", result.stderr)

    def test_platform_and_lock_validation_need_no_external_tools(self):
        with tempfile.TemporaryDirectory() as directory:
            output = Path(directory) / "output"
            output.write_text("existing=output\n")
            result = run_plan("inputs", env={
                **VALID_INPUTS, "PATH": "", "PLATFORMS_INPUT": " WEB , Linux ",
                "GITHUB_OUTPUT": str(output),
            })
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertEqual(output.read_text(), 'existing=output\npackage_platforms=["web", "linux"]\n')
            result = run_plan("dev-target", env={
                "PATH": "", "CURRENT_REPOSITORY": "goplus/spx",
                "CURRENT_REF": "refs/heads/dev", "RELEASE_TAG_INPUT": "",
            })
            self.assertEqual(result.returncode, 0, result.stderr)

    def test_release_input_validation(self):
        for operation, repository, tag, ok in (
            ("dry-run", "someone/spx", "v4.0.0", True),
            ("publish-runtime", "goplus/spx", "v4.0.0", True),
            ("publish-release", "goplus/spx", "v4.0.0", True),
            ("publish-release", "someone/spx", "v4.0.0", False),
            ("publish-runtime", "someone/spx", "v4.0.0", False),
            ("dry-run", "goplus/spx", "v4.0.1", False),
            ("dry-run", "goplus/spx", "", False),
            ("unknown", "goplus/spx", "v4.0.0", False),
            ("", "goplus/spx", "v4.0.0", False),
        ):
            with self.subTest(operation=operation, repository=repository, tag=tag), tempfile.TemporaryDirectory() as directory:
                output = Path(directory) / "output"
                output.write_text("existing=output\n")
                result = run_plan("inputs", env={
                    **VALID_INPUTS, "OPERATION_INPUT": operation, "CURRENT_REPOSITORY": repository,
                    "RELEASE_TAG_INPUT": tag, "GITHUB_OUTPUT": str(output),
                })
                self.assertEqual(result.returncode == 0, ok, result.stderr)
                expected = "existing=output\n"
                if ok:
                    platforms = [] if operation == "publish-runtime" else ["web", "macos", "windows", "linux"]
                    expected += f"package_platforms={json.dumps(platforms)}\n"
                self.assertEqual(output.read_text(), expected)

    def test_only_release_planning_writes_a_runtime_source(self):
        sources = {("ready", ""): "published", ("missing", "build"): "build-engine", ("missing", "reuse"): "reuse-engine"}
        states = ("ready", "missing", "incompatible", "unknown", "")
        # Development npm does not receive an engine decision.
        for state, engine in itertools.product(states, (None, "", "build", "reuse", "other")):
            dev_npm = engine is None
            command = "dev-runtime-policy" if dev_npm else "runtime-policy"
            with self.subTest(command=command, state=state, engine=engine), tempfile.TemporaryDirectory() as directory:
                output = Path(directory) / "output"
                env = {"RUNTIME_STATE": state, "RUNTIME_REASON": "identity changed", "GITHUB_OUTPUT": str(output)}
                if not dev_npm:
                    env["ENGINE_STATE"] = engine
                result = run_plan(command, env=env)
                source = sources.get((state, engine))
                allowed = state == "ready" if dev_npm else source is not None
                self.assertEqual(result.returncode == 0, allowed, result.stderr)
                if source:
                    self.assertEqual(output.read_text(), f"runtime_source={source}\n")
                else:
                    self.assertFalse(output.exists())
                if state == "incompatible":
                    self.assertIn("Runtime version bump required", result.stdout)
                    self.assertIn("make bump-release", result.stderr)
                if dev_npm and state == "missing":
                    self.assertIn("Published runtime required", result.stdout)

    def test_runtime_policy_requires_both_resolver_outputs(self):
        for missing, env in (("ENGINE_STATE", {"RUNTIME_STATE": "ready"}), ("RUNTIME_STATE", {"ENGINE_STATE": "build"})):
            with self.subTest(env=env), self.assertRaisesRegex(KeyError, missing):
                plan.select_runtime_source(env)

    def test_runtime_jobs_must_match_the_planned_source(self):
        jobs = ("plan-release", "check-source", "build-engine", "reuse-engine")
        statuses = ("success", "failure", "skipped", "cancelled", None)
        for source, expected in (
            ("published", ("success", "success", "skipped", "skipped")),
            ("build-engine", ("success", "success", "success", "skipped")),
            ("reuse-engine", ("success", "success", "skipped", "success")),
            ("unknown", None), (None, None),
        ):
            for results in itertools.product(statuses, repeat=len(jobs)):
                needs = {job: {"result": result} for job, result in zip(jobs, results) if result is not None}
                if source and "plan-release" in needs:
                    needs["plan-release"]["outputs"] = {"runtime_source": source}
                with self.subTest(source=source, results=results):
                    env = {"NEEDS_JSON": json.dumps(needs)}
                    if results == expected:
                        result = run_plan("runtime-prerequisites", env=env)
                        self.assertEqual(result.returncode, 0, result.stderr)
                        self.assertIn(source, result.stdout)
                    else:
                        self.assertRaises(ValueError, plan.verify_runtime_prerequisites, env)

    def test_failed_plan_is_reported_before_missing_outputs(self):
        needs = {"plan-release": {"result": "failure"}}
        result = run_plan("runtime-prerequisites", env={"NEEDS_JSON": json.dumps(needs)})
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("plan-release: expected success, got failure", result.stderr)

    def test_ancestry_summary_distinguishes_reuse_candidate_and_failures(self):
        for source, ancestry, ref, ref_commit, succeeds, message in (
            ("published", "", "", "", True, "immutable runtime reuse"),
            ("build-engine", "ancestor", "canonical", "b" * 40, True, "eligible for publication"),
            ("reuse-engine", "premerge", "canonical", "b" * 40, True, "publication is blocked"),
            ("build-engine", "failure", "canonical", "b" * 40, False, "verification failed"),
            ("build-engine", "ancestor", "canonical", "", False, "incomplete identity outputs"),
            ("reuse-engine", "ancestor", "", "b" * 40, False, "incomplete identity outputs"),
        ):
            with self.subTest(source=source, ancestry=ancestry, ref=ref, commit=ref_commit), tempfile.TemporaryDirectory() as directory:
                summary = Path(directory) / "summary"
                result = run_plan("ancestry-summary", env={
                    "RUNTIME_SOURCE": source, "RUNTIME_REASON": "identity matches",
                    "ANCESTRY_STATUS": ancestry, "GODOT_COMMIT": "a" * 40,
                    "GODOT_REPOSITORY": "https://github.com/goplus/godot.git",
                    "GODOT_REF": ref, "GODOT_REF_COMMIT": ref_commit,
                    "OPERATION_INPUT": "dry-run", "GITHUB_STEP_SUMMARY": str(summary),
                })
                self.assertEqual(result.returncode == 0, succeeds, result.stderr)
                self.assertIn(message, summary.read_text())
                if not ref:
                    lock = json.loads((REPO_ROOT / "internal/release/runtime.lock.json").read_text())
                    self.assertIn(f"| Canonical ref | `{lock['godot']['ref']}` |", summary.read_text())

    def test_release_platform_selection_preserves_output_order_and_validation(self):
        cases = (
            ("dry-run", "all", ("web", "macos", "windows", "linux")),
            ("dry-run", " WINDOWS , web ", ("web", "windows")),
            ("dry-run", "linux", "include web in platforms"),
            ("dry-run", "web,web", "Duplicate platform: web"),
            ("dry-run", "other", "Unsupported platform: other"),
            ("dry-run", "", "Platforms must not be empty"),
            *(("dry-run", platforms, "Platforms must not contain empty values")
              for platforms in (",", ",web", "web,,linux", "web,", "web, ,linux")),
            ("publish-release", "all", ("web", "macos", "windows", "linux")),
            ("publish-release", "web", "Publishing requires platforms=all"),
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
                    self.assertEqual(output.read_text(), f"package_platforms={json.dumps(expected)}\n")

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
                completed = run_plan(
                    "dev-target",
                    env={
                        "CURRENT_REF": ref,
                        "CURRENT_REPOSITORY": repository,
                        "RELEASE_TAG_INPUT": release_tag,
                        "DEFAULT_RELEASE_TAG": "v4.0.1",
                    },
                )
                self.assertEqual(completed.returncode == 0, succeeds, completed.stderr)


if __name__ == "__main__":
    unittest.main()
