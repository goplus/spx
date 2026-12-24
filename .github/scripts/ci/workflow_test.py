#!/usr/bin/env python3

import itertools
import json
import os
from pathlib import Path
import sys
import tempfile
import unittest
from zipfile import ZipFile

import runtime_policy
from test_support import (REPO_ROOT, SCRIPTS, WORKFLOWS, action_steps, job_condition, job_needs, write_executable,
                        load_workflow, named_step, run_command, run_shell,
                        step_script)

CI_WORKFLOW_PATH = WORKFLOWS / "ci.yml"
SOURCE_CHECKS_WORKFLOW_PATH = WORKFLOWS / "check_source.yml"
GO_BUILD_WORKFLOW_PATH = WORKFLOWS / "build_go.yml"
WEB_BUILD_WORKFLOW_PATH = WORKFLOWS / "build_web.yml"
NPM_WORKFLOW_PATH = WORKFLOWS / "publish_npm.yml"
MODULE_WORKFLOW_PATH = WORKFLOWS / "test_godot_module.yml"


class SourceChecksWorkflowTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.job = load_workflow(SOURCE_CHECKS_WORKFLOW_PATH)["jobs"]["check-source"]

    def test_ci_and_release_always_check_generated_files(self):
        for workflow in (CI_WORKFLOW_PATH, WORKFLOWS / "build_release.yml"):
            check = load_workflow(workflow)["jobs"]["check-source"]
            self.assertEqual(check["uses"], "./.github/workflows/check_source.yml")
            self.assertNotIn("if", check)
        command = "bash .github/scripts/ci/check_generated.sh"
        step, = (s for s in self.job["steps"] if s.get("run") == command)
        self.assertNotIn("if", step)
        self.assertEqual(step.get("continue-on-error", "false"), "false")

    def test_suites_forward_coverage_outputs_and_keep_native_platforms(self):
        suites = {
            "web": "web-tests", "web-process": "web-process-tests",
            "tools": "tool-tests", "codegen": "codegen-tests", "native": "go-tests",
        }
        steps = self.job["steps"]
        artifact = action_steps(self.job, "actions/upload-artifact")[0]
        for suite, step_id in suites.items():
            step = next(step for step in steps if step.get("id") == step_id)
            self.assertEqual(step["run"], f"bash .github/scripts/ci/test_go_coverage.sh {suite}")
            self.assertNotIn("working-directory", step)
            self.assertFalse({"GOOS", "GOARCH"} & step.get("env", {}).keys())
            self.assertIn(f"${{{{ steps.{step_id}.outputs.coverage }}}}", artifact["with"]["path"])
            self.assertLess(steps.index(step), steps.index(artifact))
        self.assertEqual(artifact["if"], "inputs.collect_coverage")
        for key, value in {"name": "coverage-source", "if-no-files-found": "error", "overwrite": "true"}.items():
            self.assertEqual(artifact["with"][key], value)
        abi = named_step(self.job, "Test Web ABI memory ownership")
        self.assertEqual(abi["env"]["GDSPX_SANITIZERS"], "address,undefined")
        self.assertIn("bash godot_modules/spx/web/tests/run_string_abi_test.sh", abi["run"])

    def test_native_386_executes_cgo_tests_and_uploads_coverage(self):
        self.assertEqual(self.job["runs-on"], "ubuntu-latest")
        setup = named_step(self.job, "Set up 32-bit native test dependencies")
        self.assertEqual(setup["uses"], "./.github/actions/install-linux-dependencies")
        self.assertEqual(setup["with"], {"profile": "multilib"})
        self.assertEqual(setup["timeout-minutes"], "20")
        test = named_step(self.job, "Test 32-bit native binding")
        self.assertEqual(test["env"], {"GOOS": "linux", "GOARCH": "386", "CGO_ENABLED": "1"})
        self.assertEqual(test["run"], "go test -v -coverprofile=coverage-native-386.out "
                         "-covermode=atomic ./internal/gdengine/binding/native")
        artifact = action_steps(self.job, "actions/upload-artifact")[0]
        self.assertIn("coverage-native-386.out", artifact["with"]["path"].splitlines())
        steps = self.job["steps"]
        self.assertLess(steps.index(setup), steps.index(test))
        self.assertLess(steps.index(test), steps.index(artifact))
        for step in (setup, test):
            self.assertNotIn("if", step)
            self.assertNotIn("continue-on-error", step)


class CoverageWorkflowTest(unittest.TestCase):
    def test_coverage_publication_events(self):
        workflow = load_workflow(CI_WORKFLOW_PATH)
        self.assertEqual(set(workflow["on"]), {"push", "pull_request", "merge_group"})
        self.assertEqual(workflow["on"]["push"], {
            "branches-ignore": ["gh-readonly-queue/**"], "tags": ["**"],
        })
        publish = workflow["jobs"]["ci-gate"]["env"]["PUBLISH_COVERAGE"]
        self.assertEqual(job_condition({"if": publish}),
                         "github.repository=='goplus/spx'&&("
                         "github.event_name=='pull_request'||github.event_name=='merge_group'||"
                         "(github.event_name=='push'&&github.ref=='refs/heads/dev'))")

    def test_coverage_is_uploaded_only_after_the_selected_ci_path_passes(self):
        workflow = load_workflow(CI_WORKFLOW_PATH)
        jobs = workflow["jobs"]
        coverage = jobs["ci-gate"]
        self.assertEqual(workflow["permissions"], {
            "contents": "read",
        })
        self.assertNotIn("permissions", coverage)
        self.assertEqual(jobs["check-source"]["with"]["collect_coverage"], "true")
        go, cpp, finalize = action_steps(coverage, "codecov/codecov-action")
        for key, value in {"files": "${{ steps.profiles.outputs.coverage }}", "slug": "${{ github.repository }}",
                           "flags": "go", "disable_search": "true", "fail_ci_if_error": "true"}.items():
            self.assertEqual(go["with"][key], value)
        self.assertEqual(cpp["with"], {
            "slug": "${{ github.repository }}", "files": "coverage/cpp/coverage.xml", "flags": "cpp",
            "disable_search": "true", "fail_ci_if_error": "true",
        })
        self.assertEqual(finalize["with"], {
            "slug": "${{ github.repository }}", "run_command": "send-notifications", "fail_ci_if_error": "true",
        })
        for path in CI_WORKFLOW_PATH.parent.glob("*.yml"):
            count = sum(len(action_steps(job, "codecov/codecov-action"))
                        for job in load_workflow(path)["jobs"].values() if "steps" in job)
            self.assertEqual(count, 3 if path == CI_WORKFLOW_PATH else 0, path.name)
        go_download, cpp_download = action_steps(coverage, "actions/download-artifact")
        self.assertEqual(go_download["with"], {"pattern": "coverage-{source,macos,windows}", "path": "coverage"})
        self.assertEqual(cpp_download["with"], {"name": "coverage-spx-cpp", "path": "coverage/cpp"})
        collector = named_step(coverage, "Collect Go coverage profiles")
        self.assertEqual(collector["run"], 'python3 .github/scripts/ci/collect_coverage.py coverage --github-output "$GITHUB_OUTPUT"')
        guard = named_step(coverage, "Verify required CI path passed")
        ordered = (guard, go_download, cpp_download, collector, go, cpp, finalize)
        indices = [coverage["steps"].index(step) for step in ordered]
        self.assertEqual(indices, sorted(indices))
        for step in ordered:
            self.assertNotIn("continue-on-error", step)
            condition = "success()" if step == guard else "env.PUBLISH_COVERAGE == 'true'"
            if step in (cpp, cpp_download):
                condition += " && needs.test-godot-module.result == 'success'"
            self.assertEqual(step.get("if", "success()"), condition)
        static = load_workflow(SOURCE_CHECKS_WORKFLOW_PATH)
        self.assertEqual(static["on"]["workflow_call"]["inputs"]["collect_coverage"]["default"], "false")

        self.assertEqual(coverage["steps"][-1], finalize)

    def test_module_workflow_keeps_its_gate_without_publishing_partial_coverage(self):
        workflow = load_workflow(MODULE_WORKFLOW_PATH)
        self.assertEqual(workflow["permissions"], {"contents": "read"})
        gate = workflow["jobs"]["integration-gate"]
        self.assertEqual(job_needs(gate), ("resolve-inputs", "test-module"))
        self.assertEqual(job_condition(gate), "!cancelled()")
        self.assertEqual(gate["steps"][0]["name"], "Verify integration checks passed")
        self.assertNotIn("continue-on-error", gate)
        for step in gate["steps"]:
            self.assertNotIn("continue-on-error", step)
            self.assertEqual(step.get("if", "success()"), "success()")

    def test_integration_gate_rejects_unsuccessful_builds(self):
        gate = load_workflow(MODULE_WORKFLOW_PATH)["jobs"]["integration-gate"]
        step = named_step(gate, "Verify integration checks passed")
        self.assertEqual(step["shell"], "python")
        self.assertEqual(step["env"], {"NEEDS_JSON": "${{ toJSON(needs) }}"})

        def run_gate(needs):
            return run_command([sys.executable, "-c", step["run"]], env={"NEEDS_JSON": json.dumps(needs)})

        success = {job: {"result": "success"} for job in ("resolve-inputs", "test-module")}
        result = run_gate(success)
        self.assertEqual(result.returncode, 0, result.stderr)
        for job in success:
            for status in ("failure", "cancelled", "skipped", "", None):
                with self.subTest(job=job, status=status):
                    result = run_gate({**success, job: {"result": status}})
                    self.assertNotEqual(result.returncode, 0)
                    self.assertIn(f"{job}: {status}", result.stderr)
            for needs in ({**success, job: {}}, {key: value for key, value in success.items() if key != job}):
                with self.subTest(job=job, missing_result=needs):
                    result = run_gate(needs)
                    self.assertNotEqual(result.returncode, 0)
                    self.assertIn(f"{job}: missing", result.stderr)

    def test_combined_coverage_checks_preserve_cpp_carryforward(self):
        config = load_workflow(WORKFLOWS.parent / "codecov.yml")
        self.assertEqual(config["flags"], {
            "go": {"carryforward": "false"},
            "cpp": {"paths": ["godot_modules/spx/"], "carryforward": "true"},
        })
        self.assertEqual(config["comment"]["show_carryforward_flags"], "true")
        self.assertEqual(config["codecov"]["notify"], {
            "manual_trigger": "true", "wait_for_ci": "false",
        })
        # Both status checks include the combined Go and C++ report.
        for check in ("project", "patch"):
            self.assertEqual(config["coverage"]["status"][check]["default"], {"informational": "true"})

    def test_collection_requires_every_source_and_keeps_module_profiles(self):
        script = SCRIPTS / "ci/collect_coverage.py"
        sources = {
            "source": ["coverage.out", "internal/cmd/codegen/coverage.out", "coverage-web.out"],
            "macos": ["coverage-buildctl-macos.out"],
            "windows": ["coverage-buildctl-windows.out", "coverage-engine-windows.out", "coverage-fileutil-windows.out"],
        }
        for missing in (None, *sources):
            for empty_directory in (False, True) if missing else (False,):
                with self.subTest(missing=missing, empty_directory=empty_directory), tempfile.TemporaryDirectory(prefix="spx coverage ") as directory:
                    root = Path(directory)
                    output = root / "output"
                    # Unknown artifacts and local reports must not be uploaded.
                    for name in ("coverage.out", "coverage/coverage-unrelated/coverage.out",
                                 "coverage/coverage-spx-cpp/coverage.xml"):
                        path = root / name
                        path.parent.mkdir(parents=True, exist_ok=True)
                        path.write_text("unrelated\n")
                    profiles = []
                    for source, names in sources.items():
                        source_dir = root / "coverage" / f"coverage-{source}"
                        if source == missing:
                            if empty_directory:
                                source_dir.mkdir(parents=True)
                            continue
                        for name in names:
                            path = source_dir / name
                            path.parent.mkdir(parents=True, exist_ok=True)
                            path.write_text("mode: atomic\n")
                            profiles.append(path.relative_to(root).as_posix())
                    result = run_command([sys.executable, str(script), "coverage", "--github-output", str(output)], cwd=root)
                    if missing:
                        self.assertNotEqual(result.returncode, 0)
                        self.assertIn(f"No coverage profiles found for {missing}", result.stderr)
                        self.assertFalse(output.exists())
                    else:
                        self.assertEqual(result.returncode, 0, result.stderr)
                        self.assertEqual(output.read_text(), f"coverage={','.join(sorted(profiles))}\n")


class GoBuildWorkflowTest(unittest.TestCase):
    def test_native_coverage_uses_build_runners_and_unique_uploads(self):
        job = load_workflow(GO_BUILD_WORKFLOW_PATH)["jobs"]["build-go"]
        targets = job["strategy"]["matrix"]["include"]
        self.assertEqual({target["coverage-suite"] for target in targets}, {"", "macos", "windows"})
        self.assertEqual(job["runs-on"], "${{ matrix.os }}")
        test = named_step(job, "Test native platform behavior")
        self.assertEqual(test["id"], "native-tests")
        self.assertEqual(test["env"]["COVERAGE_SUITE"], "${{ matrix.coverage-suite }}")
        self.assertEqual(test["run"], 'bash .github/scripts/ci/test_go_coverage.sh "$COVERAGE_SUITE"')
        upload = named_step(job, "Save native coverage for combined upload")
        for step in (test, upload):
            self.assertEqual(step["if"], "matrix.coverage-suite != ''")
        self.assertEqual(upload["with"]["name"], "coverage-${{ matrix.coverage-suite }}")
        self.assertEqual(upload["with"]["path"], "${{ steps.native-tests.outputs.coverage }}")
        self.assertEqual(upload["with"]["overwrite"], "true")
        self.assertEqual(upload["with"]["if-no-files-found"], "error")
        self.assertLess(job["steps"].index(test), job["steps"].index(upload))
        self.assertNotIn("continue-on-error", job)
        for step in job["steps"]:
            self.assertFalse({"GOOS", "GOARCH"} & step.get("env", {}).keys())
        self.assertEqual(named_step(job, "Build cmd/ispxnative")["run"], "./build.sh")

    def test_build_discovery_preserves_packages_and_stops_on_failure(self):
        job = load_workflow(GO_BUILD_WORKFLOW_PATH)["jobs"]["build-go"]
        script = step_script(job, "Build Go packages")
        trace = '''go() {
  if [ "$1" = list ]; then
    printf '%s\\n' github.com/goplus/spx/v4 github.com/goplus/spx/v4/cmd/ispxnative github.com/goplus/spx/v4/fs
    return "${LIST_EXIT:-0}"
  fi
  printf '%s\\n' "$*"
}
''' + script
        for code in (0, 7):
            with self.subTest(code=code):
                result = run_shell(trace, env={"LIST_EXIT": str(code)})
                self.assertEqual(result.returncode, code, result.stderr)
                self.assertEqual(result.stdout, "build -v github.com/goplus/spx/v4 github.com/goplus/spx/v4/fs\n" if code == 0 else "")


class ProductBuildWorkflowTest(unittest.TestCase):
    def test_required_checks_disable_go_workspaces(self):
        for path, name in ((SOURCE_CHECKS_WORKFLOW_PATH, "check-source"), (GO_BUILD_WORKFLOW_PATH, "build-go")):
            job = load_workflow(path)["jobs"][name]
            self.assertEqual(job["env"]["GOWORK"], "off")

    def test_web_builds_share_one_action(self):
        for path, job_name in ((WEB_BUILD_WORKFLOW_PATH, "build-web"),
                               (WORKFLOWS / "package_web.yml", "package-web"),
                               (NPM_WORKFLOW_PATH, "publish-npm")):
            with self.subTest(workflow=path.name):
                job = load_workflow(path)["jobs"][job_name]
                builds = action_steps(job, "./.github/actions/build-web-bundle")
                self.assertEqual(len(builds), 1)
                if path == NPM_WORKFLOW_PATH:
                    self.assertEqual(builds[0]["if"], "inputs.release_artifact == ''")
                for step in job["steps"]:
                    self.assertNotIn("runtime export-web", step.get("run", ""))


class CIWorkflowTest(unittest.TestCase):
    required = dict.fromkeys(("check-source", "build-go", "resolve-runtime"), "success")
    expected_paths = {
        "published": {**required, "test-godot-module": "skipped",
                      "build-web-from-release": "success", "build-web-from-module": "skipped"},
        "module": {**required, "test-godot-module": "success",
                   "build-web-from-release": "skipped", "build-web-from-module": "success"},
    }

    @classmethod
    def setUpClass(cls):
        cls.jobs = load_workflow(CI_WORKFLOW_PATH)["jobs"]
        web = load_workflow(WEB_BUILD_WORKFLOW_PATH)
        cls.web_inputs = web["on"]["workflow_call"]["inputs"]
        cls.web_job = web["jobs"]["build-web"]
        cls.candidate, = (s for s in cls.web_job["steps"] if s.get("id") == "release")

    def test_spxbench_candidate_is_uploaded_for_all_prs_to_canonical_dev(self):
        for name, use_artifacts in (("build-web-from-release", "false"), ("build-web-from-module", "true")):
            build = self.jobs[name]
            self.assertEqual(build["with"].get("engine_artifacts", "false"), use_artifacts)
            self.assertEqual(build["uses"], "./.github/workflows/build_web.yml")
            candidate = job_condition({"if": build["with"]["upload_candidate"]})
            self.assertCountEqual(candidate.split("&&"), [
                "github.repository=='goplus/spx'", "github.event_name=='pull_request'", "github.base_ref=='dev'",
            ])
            self.assertNotIn("secrets", build)
            self.assertNotIn("permissions", build)
        self.assertNotIn("run-spxbench-suite", self.jobs)

    def test_ci_provides_the_normal_web_candidate_and_its_spx_version(self):
        self.assertEqual(set(self.web_inputs), {"upload_candidate", "engine_artifacts"})
        for spec in self.web_inputs.values():
            self.assertEqual(spec["type"], "boolean")
            self.assertEqual(spec["default"], "false")
        job = self.web_job
        build, = action_steps(job, "./.github/actions/build-web-bundle")
        upload, = action_steps(job, "actions/upload-artifact")
        self.assertNotIn("if", build)
        self.assertNotIn("make build-", str(job))
        for step in (self.candidate, upload):
            self.assertEqual(job_condition(step), "inputs.upload_candidate")
        steps = job["steps"]
        self.assertTrue(steps.index(build) < steps.index(self.candidate) < steps.index(upload))
        self.assertEqual(upload["with"], {
            "name": "spxbench-pr-${{ github.event.pull_request.number }}-${{ github.sha }}-${{ steps.release.outputs.version }}",
            "path": "spx_web.zip", "if-no-files-found": "error", "retention-days": "7", "overwrite": "true",
        })

    def test_web_bundle_reuses_source_integration_assets(self):
        module = load_workflow(MODULE_WORKFLOW_PATH)["jobs"]["test-module"]
        self.assertEqual(module["with"]["export_web_assets"], "true")
        web = self.web_job
        bundle, = action_steps(web, "./.github/actions/build-web-bundle")
        downloads = action_steps(web, "actions/download-artifact")
        self.assertEqual([step["with"]["name"] for step in downloads],
                         ["spx-module-editor-linux-x86_64", "spx-module-web"])
        self.assertEqual(web["env"]["ENGINE_ASSET_DIR"], "${{ inputs.engine_artifacts && 'runtime-assets' || '' }}")
        self.assertEqual(bundle["with"]["engine-asset-dir"], "${{ env.ENGINE_ASSET_DIR }}")
        for step in downloads:
            self.assertEqual(job_condition(step), "inputs.engine_artifacts")
            self.assertEqual(step["with"]["path"], bundle["with"]["engine-asset-dir"])
            self.assertLess(web["steps"].index(step), web["steps"].index(bundle))

    def test_only_valid_web_archives_get_a_candidate_version(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            output = root / "outputs"
            archive = root / "spx_web.zip"
            write_executable(root / "go", """#!/bin/sh
[ "$*" = "run ./.github/cmd/runtime-version --github-output $GITHUB_OUTPUT" ] || exit 2
echo version=1.2.3 >> "$GITHUB_OUTPUT"
""")
            env = {"PATH": f"{root}:{os.environ['PATH']}", "GITHUB_OUTPUT": str(output)}
            for case in ("missing", "corrupt", "valid"):
                with self.subTest(archive=case):
                    if case == "corrupt":
                        archive.write_bytes(b"truncated")
                    elif case == "valid":
                        with ZipFile(archive, "w") as bundle:
                            bundle.writestr("spx.wasm", b"fixture")
                    result = run_shell(self.candidate["run"], cwd=root, env=env)
                    self.assertEqual(result.returncode == 0, case == "valid", result.stderr)
                    self.assertEqual(output.exists(), case == "valid")
            self.assertEqual(output.read_text(), "version=1.2.3\n")

    def test_web_builds_follow_the_selected_runtime(self):
        published = self.jobs["build-web-from-release"]
        self.assertEqual(job_needs(published), ("resolve-runtime",))
        self.assertEqual(job_condition(published), "needs.resolve-runtime.outputs.runtime_source=='published'")
        module = self.jobs["test-godot-module"]
        self.assertIn("resolve-runtime", job_needs(module))
        self.assertEqual(job_condition(module), "needs.resolve-runtime.outputs.runtime_source=='module'")
        self.assertEqual(job_needs(self.jobs["build-web-from-module"]), ("test-godot-module",))
        self.assertNotIn("if", self.jobs["build-web-from-module"])

    def test_runtime_resolution_selects_one_web_source(self):
        resolver = self.jobs["resolve-runtime"]
        steps = resolver["steps"]
        check, = (s for s in steps if s.get("run") == "python3 .github/scripts/runtime/lock_snapshot.py check")
        runtime, = (s for s in steps if s.get("id") == "runtime")
        step, = (s for s in steps if s.get("id") == "source")
        self.assertEqual(runtime["run"], 'go run ./.github/cmd/runtime-resolution --github-output "$GITHUB_OUTPUT"')
        self.assertLess(steps.index(check), steps.index(runtime))
        self.assertLess(steps.index(runtime), steps.index(step))
        self.assertEqual(step["env"], {
            "RUNTIME_STATE": "${{ steps.runtime.outputs.runtime_state }}",
            "RUNTIME_REASON": "${{ steps.runtime.outputs.runtime_reason }}",
        })
        self.assertEqual(resolver["outputs"]["runtime_source"], "${{ steps.source.outputs.runtime_source }}")
        cases = {"ready": "published", "missing": "module", "incompatible": "module", "unknown": None, "": None}
        for state, source in cases.items():
            with self.subTest(state=state), tempfile.TemporaryDirectory() as directory:
                output = Path(directory) / "outputs"
                summary = Path(directory) / "summary"
                result = run_shell(step["run"], cwd=REPO_ROOT, env={
                    "GITHUB_OUTPUT": str(output), "GITHUB_STEP_SUMMARY": str(summary),
                    "RUNTIME_STATE": state, "RUNTIME_REASON": "test",
                })
                self.assertEqual(result.returncode == 0, source is not None, result.stderr)
                if source:
                    self.assertEqual(output.read_text(), f"runtime_source={source}\n")
                    self.assertEqual(summary.read_text().splitlines(), [
                        "### Web runtime", "", f"- State: `{state}`", f"- Source: `{source}`", "- Reason: test",
                    ])
                else:
                    self.assertFalse(output.exists())
                    self.assertFalse(summary.exists())

    def test_missing_runtime_inputs_leave_existing_outputs_untouched(self):
        with tempfile.TemporaryDirectory() as directory:
            output = Path(directory) / "outputs"
            summary = Path(directory) / "summary"
            env = {"GITHUB_OUTPUT": str(output), "GITHUB_STEP_SUMMARY": str(summary),
                   "RUNTIME_STATE": "ready", "RUNTIME_REASON": "test"}
            for key in env:
                with self.subTest(missing=key):
                    output.write_text("existing\n")
                    summary.write_text("existing\n")
                    with self.assertRaisesRegex(KeyError, key):
                        runtime_policy.select_web_runtime({k: v for k, v in env.items() if k != key})
                    self.assertEqual(output.read_text(), "existing\n")
                    self.assertEqual(summary.read_text(), "existing\n")

    @staticmethod
    def gate_needs(source, results):
        needs = {job: {"result": result} for job, result in results.items()}
        needs["resolve-runtime"]["outputs"] = {"runtime_source": source}
        return needs

    def test_ci_gate_requires_only_the_selected_web_build(self):
        gate = self.jobs["ci-gate"]
        self.assertEqual(job_condition(gate), "!cancelled()")
        step, = (s for s in gate["steps"] if "NEEDS_JSON" in s.get("env", {}))
        self.assertEqual(step["env"], {"NEEDS_JSON": "${{ toJSON(needs) }}"})
        checkout, = action_steps(gate, "actions/checkout")
        self.assertEqual(checkout["with"]["persist-credentials"], "false")
        self.assertLess(gate["steps"].index(checkout), gate["steps"].index(step))

        for source, expected in self.expected_paths.items():
            self.assertCountEqual(job_needs(gate), expected)
            needs = self.gate_needs(source, expected)
            completed = run_shell(step["run"], cwd=REPO_ROOT, env={"NEEDS_JSON": json.dumps(needs)})
            self.assertEqual(completed.returncode, 0, completed.stderr)
            self.assertIn(source, completed.stdout)
            for job in needs:
                with self.assertRaisesRegex(ValueError, job):
                    runtime_policy.verify_ci_jobs({k: v for k, v in needs.items() if k != job})
            for invalid in ({}, {"runtime_source": "unknown"}, {"runtime_source": ""}):
                needs["resolve-runtime"]["outputs"] = invalid
                with self.assertRaisesRegex(ValueError, "runtime source"):
                    runtime_policy.verify_ci_jobs(needs)

    def test_runtime_policy_cli_rejects_invalid_invocations(self):
        for args, message in ((["unknown"], "usage:"), (["check"], "[error]")):
            result = run_command([sys.executable, runtime_policy.__file__, *args], env={"NEEDS_JSON": "{"})
            self.assertNotEqual(result.returncode, 0)
            self.assertIn(message, result.stderr)

    def test_ci_gate_checks_all_job_outcomes(self):
        jobs = job_needs(self.jobs["ci-gate"])
        statuses = ("success", "failure", "cancelled", "skipped")
        accepted = []
        for source in (*self.expected_paths, "unknown"):
            for results in itertools.product(statuses, repeat=len(jobs)):
                outcome = dict(zip(jobs, results))
                try:
                    verified = runtime_policy.verify_ci_jobs(self.gate_needs(source, outcome))
                except ValueError:
                    continue
                self.assertEqual(verified, source)
                accepted.append((source, outcome))
        self.assertCountEqual(accepted, self.expected_paths.items())


if __name__ == "__main__":
    unittest.main()
