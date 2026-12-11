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
GO_BUILD_WORKFLOW_PATH = WORKFLOWS / "build_go.yml"
WEB_BUILD_WORKFLOW_PATH = WORKFLOWS / "build_web.yml"
NPM_WORKFLOW_PATH = WORKFLOWS / "publish_npm.yml"
MODULE_WORKFLOW_PATH = WORKFLOWS / "test_godot_module.yml"


class SourceChecksWorkflowTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.job = load_workflow(SOURCE_CHECKS_WORKFLOW_PATH)["jobs"]["check-source"]

    def test_suites_forward_coverage_outputs_and_keep_native_platforms(self):
        suites = {
            "web": "web-tests", "web-process": "web-process-tests", "web-interpreter": "web-interpreter-tests",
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
        self.assertEqual(setup["run"].splitlines(), [
            "sudo apt-get update",
            "sudo apt-get install --no-install-recommends -y gcc-multilib",
        ])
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
            "source": ["coverage.out", "cmd/ispx/coverage.out", "internal/cmd/codegen/coverage.out",
                       "coverage-web.out", "cmd/ispx/coverage-web.out"],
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
        self.assertEqual(test["env"]["SPX_TEST_GO_HOST"], "1")
        source = load_workflow(SOURCE_CHECKS_WORKFLOW_PATH)["jobs"]["check-source"]
        self.assertEqual(named_step(source, "Test Go modules")["env"]["SPX_TEST_GO_HOST"], "1")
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
        web = named_step(job, "Build cmd/ispx")
        self.assertEqual(web["if"], "runner.os == 'Linux'")
        self.assertEqual(web["run"], "./build.sh --base")
        self.assertEqual(web["working-directory"], "cmd/ispx")
        bridge = named_step(job, "Build cmd/ispxnative")
        symbols = named_step(job, "Build debug native bridge and verify Go symbols")
        self.assertEqual(bridge["run"], "./build.sh")
        self.assertNotIn("SPX_GO_DEBUG", bridge.get("env", {}))
        self.assertEqual(symbols["env"]["SPX_GO_DEBUG"], "1")
        self.assertEqual(symbols["run"].splitlines()[0], "./build.sh")
        self.assertIn("check-bridge-dwarf", symbols["run"])
        self.assertLess(job["steps"].index(bridge), job["steps"].index(symbols))
        for step in (bridge, symbols):
            self.assertEqual(step["working-directory"], "cmd/ispxnative")
            self.assertNotIn("if", step)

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
    def test_required_checks_build_and_test_only_base_modules(self):
        for path, name in ((SOURCE_CHECKS_WORKFLOW_PATH, "check-source"), (GO_BUILD_WORKFLOW_PATH, "build-go")):
            job = load_workflow(path)["jobs"][name]
            self.assertEqual(job["env"]["GOWORK"], "off")
            self.assertNotIn("cmd/ispx/ai", json.dumps(job))
        static = load_workflow(SOURCE_CHECKS_WORKFLOW_PATH)["jobs"]["check-source"]
        check = named_step(static, "Ensure generated files are up to date")
        self.assertEqual(check["env"]["CHECK_EXPORT_TYPES"], "${{ inputs.check_export_types }}")
        self.assertEqual(check["run"], 'bash .github/scripts/ci/check_generated.sh --check-export-types "$CHECK_EXPORT_TYPES"')

    def test_web_builds_share_one_action(self):
        for path, job_name in ((WEB_BUILD_WORKFLOW_PATH, "build-web"),
                               (WORKFLOWS / "package_web.yml", "package-web"),
                               (NPM_WORKFLOW_PATH, "publish-npm")):
            with self.subTest(workflow=path.name):
                job = load_workflow(path)["jobs"][job_name]
                self.assertNotIn("SPX_ISPX_PROFILE", job.get("env", {}))
                builds = action_steps(job, "./.github/actions/build-web-bundle")
                self.assertEqual(len(builds), 1)
                if path == NPM_WORKFLOW_PATH:
                    self.assertEqual(builds[0]["if"], "inputs.release_artifact == ''")
                for step in job["steps"]:
                    self.assertNotIn("SPX_ISPX_PROFILE", step.get("env", {}))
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
        result_jobs = ("check-source", "build-go", "resolve-runtime", "test-godot-module", "build-web", "test-vscode")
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
