#!/usr/bin/env python3

import json
from pathlib import Path
import sys
import tempfile
import unittest

from test_support import (SCRIPTS, WORKFLOWS, action_steps, job_condition, job_needs,
                        load_workflow, named_step, run_command, run_shell,
                        step_script)

CI_WORKFLOW_PATH = WORKFLOWS / "ci.yml"
SOURCE_CHECKS_WORKFLOW_PATH = WORKFLOWS / "check_source.yml"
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
        suites = ("web", "web-process", "tools", "codegen", "native", "native-386")
        steps = self.job["steps"]
        artifact, = action_steps(self.job, "actions/upload-artifact")
        producers = {step["id"]: step for step in steps[:steps.index(artifact)] if "id" in step}
        for suite in suites:
            step = producers[suite]
            self.assertEqual(step["run"], f"bash .github/scripts/ci/test_go_coverage.sh {suite}")
            self.assertNotIn("if", step)
            self.assertNotIn("working-directory", step)
            self.assertFalse({"GOOS", "GOARCH", "COLLECT_COVERAGE"} & step.get("env", {}).keys())
        self.assertCountEqual(artifact["with"]["path"].splitlines(),
                              [f"${{{{ steps.{suite}.outputs.coverage }}}}" for suite in suites])
        self.assertEqual(self.job["env"]["COLLECT_COVERAGE"], "${{ inputs.collect_coverage }}")
        self.assertEqual(artifact["if"], "inputs.collect_coverage")
        for key, value in {"name": "coverage-source", "if-no-files-found": "error", "overwrite": "true"}.items():
            self.assertEqual(artifact["with"][key], value)
        abi = named_step(self.job, "Test Web ABI memory ownership")
        self.assertEqual(abi["env"]["GDSPX_SANITIZERS"], "address,undefined")
        self.assertIn("bash godot_modules/spx/web/tests/run_string_abi_test.sh", abi["run"])

    def test_native_386_installs_multilib_before_testing(self):
        self.assertEqual(self.job["runs-on"], "ubuntu-latest")
        setup = named_step(self.job, "Set up 32-bit native test dependencies")
        self.assertEqual(setup["uses"], "./.github/actions/install-linux-dependencies")
        self.assertEqual(setup["with"], {"profile": "multilib"})
        self.assertEqual(setup["timeout-minutes"], "20")
        test = named_step(self.job, "Test 32-bit native binding")
        self.assertEqual(test["id"], "native-386")
        steps = self.job["steps"]
        self.assertLess(steps.index(setup), steps.index(test))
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
        jobs = workflow["jobs"]
        policy = jobs["check-source"]["with"]["collect_coverage"]
        self.assertEqual(job_condition({"if": policy}),
                         "github.repository=='goplus/spx'&&("
                         "github.event_name=='pull_request'||github.event_name=='merge_group'||"
                         "(github.event_name=='push'&&github.ref=='refs/heads/dev'))")

        self.assertEqual(jobs["build-go"]["env"]["COLLECT_COVERAGE"], policy)
        self.assertEqual(jobs["ci-gate"]["env"]["PUBLISH_COVERAGE"], policy)
        collect = load_workflow(SOURCE_CHECKS_WORKFLOW_PATH)["on"]["workflow_call"]["inputs"]["collect_coverage"]
        self.assertEqual(collect["type"], "boolean")
        self.assertEqual(collect["default"], "false")
        release = load_workflow(WORKFLOWS / "build_release.yml")["jobs"]["check-source"]
        self.assertNotIn("collect_coverage", release.get("with", {}))

    def test_coverage_is_uploaded_only_after_the_selected_ci_path_passes(self):
        workflow = load_workflow(CI_WORKFLOW_PATH)
        gate = workflow["jobs"]["ci-gate"]
        self.assertEqual(workflow["permissions"], {"contents": "read"})
        self.assertNotIn("permissions", gate)
        guard, = (s for s in gate["steps"] if "NEEDS_JSON" in s.get("env", {}))
        publish, = action_steps(gate, "./.github/actions/publish-coverage")
        self.assertEqual(job_condition(publish), "env.PUBLISH_COVERAGE=='true'")
        self.assertLess(gate["steps"].index(guard), gate["steps"].index(publish))
        self.assertNotIn("if", guard)
        self.assertNotIn("continue-on-error", guard)
        self.assertNotIn("continue-on-error", publish)
        self.assertEqual(publish["with"], {"include-cpp": "${{ needs.test-godot-module.result == 'success' }}"})

    def test_coverage_action_uploads_every_required_report_before_notification(self):
        coverage = load_workflow(WORKFLOWS.parent / "actions/publish-coverage/action.yml")["runs"]
        go, cpp, finalize = action_steps(coverage, "codecov/codecov-action")
        required = {"slug": "${{ github.repository }}", "fail_ci_if_error": "true"}
        for step, flag, files in ((go, "go", "${{ steps.profiles.outputs.coverage }}"),
                                  (cpp, "cpp", "coverage/cpp/coverage.xml")):
            self.assertEqual(step["with"], {**required, "files": files, "flags": flag, "disable_search": "true"})
        self.assertEqual(finalize["with"], {**required, "run_command": "send-notifications"})
        for path in CI_WORKFLOW_PATH.parent.glob("*.yml"):
            for name, job in load_workflow(path)["jobs"].items():
                if "steps" not in job:
                    continue
                self.assertFalse(action_steps(job, "codecov/codecov-action"), path.name)
                if (path, name) != (CI_WORKFLOW_PATH, "ci-gate"):
                    self.assertFalse(action_steps(job, "./.github/actions/publish-coverage"), path.name)
        go_download, cpp_download = action_steps(coverage, "actions/download-artifact")
        self.assertEqual(go_download["with"], {"pattern": "coverage-{source,macos,windows}", "path": "coverage"})
        self.assertEqual(cpp_download["with"], {"name": "coverage-spx-cpp", "path": "coverage/cpp"})
        collector = named_step(coverage, "Collect Go coverage profiles")
        self.assertEqual(collector["run"], 'python3 .github/scripts/ci/collect_coverage.py coverage --github-output "$GITHUB_OUTPUT"')
        ordered = [go_download, cpp_download, collector, go, cpp, finalize]
        self.assertEqual(coverage["steps"], ordered)
        for step in ordered:
            self.assertNotIn("continue-on-error", step)
            condition = "inputs.include-cpp == 'true'" if step in (cpp, cpp_download) else "success()"
            self.assertEqual(step.get("if", "success()"), condition)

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
    def test_native_suites_run_on_matching_hosts_with_optional_uploads(self):
        job = load_workflow(CI_WORKFLOW_PATH)["jobs"]["build-go"]
        self.assertEqual(job["strategy"]["fail-fast"], "false")
        targets = job["strategy"]["matrix"]["include"]
        self.assertCountEqual(targets, [
            {"os": "ubuntu-latest"},
            {"os": "macos-latest", "suite": "macos"},
            {"os": "windows-latest", "suite": "windows"},
        ])
        self.assertEqual(job["runs-on"], "${{ matrix.os }}")
        test, = (step for step in job["steps"] if step.get("id") == "native-tests")
        self.assertEqual(test["env"]["TEST_SUITE"], "${{ matrix.suite }}")
        self.assertEqual(test["run"], 'bash .github/scripts/ci/test_go_coverage.sh "$TEST_SUITE"')
        upload, = action_steps(job, "actions/upload-artifact")
        self.assertEqual(test["if"], "matrix.suite")
        self.assertEqual(upload["if"], "matrix.suite && env.COLLECT_COVERAGE == 'true'")
        self.assertEqual(upload["with"]["name"], "coverage-${{ matrix.suite }}")
        self.assertEqual(upload["with"]["path"], "${{ steps.native-tests.outputs.coverage }}")
        self.assertEqual(upload["with"]["overwrite"], "true")
        self.assertEqual(upload["with"]["if-no-files-found"], "error")
        self.assertLess(job["steps"].index(test), job["steps"].index(upload))
        self.assertNotIn("continue-on-error", job)
        for step in job["steps"]:
            self.assertFalse({"GOOS", "GOARCH"} & step.get("env", {}).keys())
        native, = (step for step in job["steps"] if step.get("working-directory") == "cmd/ispxnative")
        self.assertEqual(native["run"], "./build.sh")

    def test_build_discovery_preserves_packages_and_stops_on_failure(self):
        job = load_workflow(CI_WORKFLOW_PATH)["jobs"]["build-go"]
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
        for path, name in ((SOURCE_CHECKS_WORKFLOW_PATH, "check-source"), (CI_WORKFLOW_PATH, "build-go")):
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
    @classmethod
    def setUpClass(cls):
        cls.jobs = load_workflow(CI_WORKFLOW_PATH)["jobs"]

    def test_spxbench_candidate_is_uploaded_for_all_prs_to_canonical_dev(self):
        build = self.jobs["build-web"]
        candidate = job_condition({"if": build["with"]["upload_candidate"]})
        self.assertCountEqual(candidate.split("&&"), [
            "github.repository=='goplus/spx'", "github.event_name=='pull_request'", "github.base_ref=='dev'",
        ])
        self.assertEqual(set(build["with"]), {"upload_candidate", "engine_artifacts"})
        self.assertNotIn("run-spxbench-suite", self.jobs)
        self.assertNotIn("secrets", build)
        self.assertNotIn("permissions", build)

    def test_ci_provides_the_normal_web_candidate_and_its_spx_version(self):
        workflow = load_workflow(WEB_BUILD_WORKFLOW_PATH)
        interface = workflow["on"]["workflow_call"]
        self.assertEqual(set(interface["inputs"]), {"upload_candidate", "engine_artifacts"})
        for name in interface["inputs"]:
            self.assertEqual(interface["inputs"][name]["type"], "boolean")
            self.assertEqual(interface["inputs"][name]["default"], "false")
        job = workflow["jobs"]["build-web"]
        build, = action_steps(job, "./.github/actions/build-web-bundle")
        upload, = action_steps(job, "actions/upload-artifact")
        self.assertNotIn("if", build)
        self.assertNotIn("make build-", str(job))
        verify = named_step(job, "Verify candidate Web archive")
        self.assertEqual(verify["run"], "unzip -t spx_web.zip")
        self.assertEqual(job_condition(verify), "inputs.upload_candidate")
        self.assertLess(job["steps"].index(build), job["steps"].index(verify))
        self.assertLess(job["steps"].index(verify), job["steps"].index(upload))
        self.assertEqual(job_condition(upload), "inputs.upload_candidate")
        self.assertEqual(upload["with"]["name"],
                         "spxbench-pr-${{ github.event.pull_request.number }}-${{ github.sha }}-${{ steps.release.outputs.version }}")
        self.assertEqual(upload["with"]["path"], "spx_web.zip")
        self.assertEqual(upload["with"]["if-no-files-found"], "error")
        self.assertEqual(upload["with"]["retention-days"], "7")
        self.assertEqual(upload["with"]["overwrite"], "true")
        version = named_step(job, "Read candidate version")
        self.assertEqual(version["run"], 'go run ./.github/cmd/runtime-version --github-output "$GITHUB_OUTPUT"')
        self.assertEqual(job_condition(version), "inputs.upload_candidate")
        self.assertLess(job["steps"].index(version), job["steps"].index(upload))
        self.assertEqual(version["id"], "release")

    def test_web_bundle_reuses_source_integration_assets(self):
        build = self.jobs["build-web"]
        self.assertCountEqual(job_needs(build), ("check-source", "resolve-runtime", "test-godot-module"))
        self.assertEqual(build["with"]["engine_artifacts"], "${{ needs.test-godot-module.result == 'success' }}")
        module = load_workflow(MODULE_WORKFLOW_PATH)["jobs"]["test-module"]
        self.assertEqual(module["with"]["export_web_assets"], "true")
        web = load_workflow(WEB_BUILD_WORKFLOW_PATH)["jobs"]["build-web"]
        bundle, = action_steps(web, "./.github/actions/build-web-bundle")
        downloads = action_steps(web, "actions/download-artifact")
        self.assertEqual([step["with"]["name"] for step in downloads],
                         ["spx-module-editor-linux-x86_64", "spx-module-web"])
        for step in downloads:
            self.assertEqual(job_condition(step), "inputs.engine_artifacts")
            self.assertEqual(step["with"]["path"], "runtime-assets")
            self.assertLess(web["steps"].index(step), web["steps"].index(bundle))
        self.assertEqual(bundle["with"]["engine-asset-dir"], "${{ inputs.engine_artifacts && 'runtime-assets' || '' }}")

    def test_ci_selects_current_build_for_an_incompatible_runtime(self):
        resolution = step_script(self.jobs["resolve-runtime"], "Resolve runtime release")
        self.assertIn("go run ./.github/cmd/runtime-resolution", resolution)
        self.assertIn('--github-output "$GITHUB_OUTPUT"', resolution)

        self.assertEqual(
            job_condition(self.jobs["test-godot-module"]),
            "needs.resolve-runtime.outputs.runtime_state=='missing'||"
            "needs.resolve-runtime.outputs.runtime_state=='incompatible'",
        )
        self.assertEqual(
            job_condition(self.jobs["build-web"]),
            "!cancelled()&&needs.check-source.result=='success'&&needs.resolve-runtime.result=='success'&&"
            "(needs.resolve-runtime.outputs.runtime_state=='ready'||needs.test-godot-module.result=='success')",
        )

        job = self.jobs["ci-gate"]
        checkouts = action_steps(job, "actions/checkout")
        self.assertEqual(len(checkouts), 1)
        self.assertEqual(checkouts[0]["with"]["persist-credentials"], "false")
        step = named_step(job, "Verify required CI path passed")
        self.assertLess(job["steps"].index(checkouts[0]), job["steps"].index(step))
        self.assertEqual(step["run"], "python3 .github/scripts/ci/check_results.py")
        result_jobs = ("check-source", "build-go", "resolve-runtime", "test-godot-module", "build-web")
        self.assertEqual(job_condition(job), "!cancelled()")
        self.assertCountEqual(job_needs(job), result_jobs)
        self.assertEqual(step["env"], {"NEEDS_JSON": "${{ toJSON(needs) }}"})

        def run_gate(needs):
            return run_command([sys.executable, str(SCRIPTS / "ci/check_results.py")],
                               env={"NEEDS_JSON": json.dumps(needs)})

        for state in ("ready", "missing", "incompatible"):
            expected = {job: {"result": "success"} for job in result_jobs}
            expected["test-godot-module"]["result"] = "skipped" if state == "ready" else "success"
            expected["build-web"]["result"] = "success"
            runtime = {"runtime_state": state, "runtime_reason": "test runtime resolution"}
            expected["resolve-runtime"]["outputs"] = runtime
            with self.subTest(state=state):
                completed = run_gate(expected)
                self.assertEqual(completed.returncode, 0, completed.stderr)
                message = ("Published runtime verified; Web normal bundle built" if state == "ready" else
                           f"Published runtime is {state}; current SPX module integration passed; Web normal bundle built")
                self.assertEqual(completed.stdout, f"[ok] {message}\n[info] Runtime resolution: test runtime resolution\n")
            for job in result_jobs:
                for result in ("success", "failure", "cancelled", "skipped", "", None):
                    if result == expected[job]["result"]:
                        continue
                    with self.subTest(state=state, job=job, result=result):
                        completed = run_gate({**expected, job: {**expected[job], "result": result}})
                        self.assertNotEqual(completed.returncode, 0)
                        self.assertIn("want " + expected[job]["result"], completed.stderr)
                with self.subTest(state=state, missing_job=job):
                    completed = run_gate({key: value for key, value in expected.items() if key != job})
                    self.assertEqual(completed.returncode, 1)
                    self.assertIn(f"{job} result is missing", completed.stderr)
                    self.assertEqual(completed.stdout, "")
            for variable in runtime:
                with self.subTest(state=state, missing_output=variable):
                    outputs = {key: value for key, value in runtime.items() if key != variable}
                    completed = run_gate({**expected, "resolve-runtime": {"result": "success", "outputs": outputs}})
                    self.assertEqual(completed.returncode, 1)
                    self.assertIn(f"Missing required input: {variable}", completed.stderr)
                    self.assertEqual(completed.stdout, "")
            # A provided empty reason remains valid.
            runtime["runtime_reason"] = ""
            completed = run_gate(expected)
            self.assertEqual(completed.returncode, 0, completed.stderr)
            self.assertTrue(completed.stdout.endswith("[info] Runtime resolution: \n"))
            for invalid_state in ("unknown", ""):
                with self.subTest(state=invalid_state):
                    runtime["runtime_state"] = invalid_state
                    completed = run_gate(expected)
                    self.assertNotEqual(completed.returncode, 0)
                    self.assertIn("Unknown runtime state", completed.stderr)


if __name__ == "__main__":
    unittest.main()
