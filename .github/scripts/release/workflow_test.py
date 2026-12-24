#!/usr/bin/env python3

import itertools
import json
import os
from pathlib import Path
import re
import sys
import tempfile
import unittest

from plan import NATIVE_TARGETS
from plan import PLATFORM_ASSETS
from test_support import (WORKFLOWS, action_steps, assert_gate_results, job_condition, job_needs,
                          load_workflow, named_step, run_command, run_shell, step_script,
                          write_executable)


class ReleaseWorkflowTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.workflow = load_workflow(WORKFLOWS / "release.yml")
        cls.jobs = cls.workflow["jobs"]
        cls.build_workflow = load_workflow(WORKFLOWS / "build_release.yml")
        cls.build_jobs = cls.build_workflow["jobs"]
        cls.suite_workflow = load_workflow(WORKFLOWS / "run_spxbench_suite.yml")
        cls.suite_job = cls.suite_workflow["jobs"]["run-spxbench-suite"]

    def test_release_identity_permissions_and_input_contract(self):
        inputs = self.workflow["on"]["workflow_dispatch"]["inputs"]
        self.assertEqual(inputs["release_tag"]["required"], "false")
        dev_target = named_step(self.jobs["validate-dev-npm"], "Validate development npm inputs")
        self.assertEqual(dev_target["env"]["DEFAULT_RELEASE_TAG"], inputs["release_tag"]["default"])
        self.assertEqual(inputs["operation"]["options"],
                         ["dry-run", "publish-runtime", "publish-release", "publish-dev-npm"])
        self.assertEqual(self.workflow["concurrency"], {"group": "spx-release", "cancel-in-progress": "false"})
        self.assertEqual(self.workflow["permissions"], {"contents": "read"})
        for name in ("publish-runtime", "prepare-spx-release", "publish-spx-release"):
            self.assertEqual(self.jobs[name]["permissions"], {"contents": "write"})
        self.assertEqual(self.jobs["run-spxbench-suite"]["permissions"], {"contents": "read", "actions": "read"})
        # npm trusted publishing keeps release.yml as its direct caller.
        for name in ("publish-npm", "publish-dev-npm"):
            self.assertEqual(self.jobs[name]["permissions"], {"contents": "read", "id-token": "write"})
            self.assertEqual(self.jobs[name]["uses"], "./.github/workflows/publish_npm.yml")
            self.assertEqual(self.jobs[name]["with"]["target"], "${{ github.sha }}")

    def test_build_boundary_exposes_only_consumed_verified_outputs(self):
        call = self.jobs["build-release"]
        self.assertEqual(call["uses"], "./.github/workflows/build_release.yml")
        self.assertEqual(call["with"], {name: f"${{{{ inputs.{name} }}}}"
                                       for name in ("operation", "release_tag", "platforms", "reuse_engine_version")})
        self.assertEqual(set(self.build_workflow["on"]), {"workflow_call"})
        self.assertEqual(self.build_workflow["permissions"], {"contents": "read"})
        self.assertNotIn("concurrency", self.build_workflow)
        self.assertTrue(all("permissions" not in job for job in self.build_jobs.values()))
        interface = self.build_workflow["on"]["workflow_call"]
        self.assertEqual(set(interface["inputs"]), set(call["with"]))
        for name, spec in interface["inputs"].items():
            self.assertEqual(spec["type"], "string")
            self.assertEqual(spec["required"], "false" if name == "reuse_engine_version" else "true")
        self.assertEqual(interface["inputs"]["reuse_engine_version"]["default"], "")
        outputs = {"release_tag", "version", "runtime_version", "runtime_tag",
                   "runtime_manifest", "runtime_state", "release_repository"}
        self.assertEqual(set(interface["outputs"]), outputs)
        self.assertEqual(set(re.findall(r"needs\.build-release\.outputs\.([a-z_]+)",
                                        (WORKFLOWS / "release.yml").read_text())), outputs)
        for name in outputs:
            self.assertEqual(interface["outputs"][name]["value"], f"${{{{ jobs.plan-release.outputs.{name} }}}}")

    def test_scripts_are_wired_after_their_source_checkout(self):
        commands = {
            "plan-release": {
                "Validate release inputs": "release/plan.py inputs",
                "Enforce runtime reuse policy": "release/plan.py runtime-policy",
                "Summarize locked Godot source ancestry": "release/plan.py ancestry-summary",
                "Validate immutable publish targets": "release/publish.py validate-targets",
            },
            "validate-dev-npm": {
                "Validate development npm inputs": "release/plan.py dev-target",
                "Require reusable development runtime": "release/plan.py dev-runtime-policy",
            },
            "prepare-spx-release": {"Prepare SPX release draft": "release/publish.py spx"},
        }
        for job_name, steps in commands.items():
            job = {**self.build_jobs, **self.jobs}[job_name]
            checkout, = action_steps(job, "actions/checkout")
            for name, command in steps.items():
                with self.subTest(job=job_name, step=name):
                    step = named_step(job, name)
                    self.assertEqual(step["run"], f"python3 .github/scripts/{command}")
                    self.assertLess(job["steps"].index(checkout), job["steps"].index(step))
        checkout, = action_steps(self.jobs["prepare-spx-release"], "actions/checkout")
        self.assertEqual(checkout["with"], {"ref": "${{ github.sha }}", "persist-credentials": "false"})
        planning = self.build_jobs["plan-release"]
        plan = named_step(planning, "Validate release inputs")
        self.assertEqual(plan["env"]["PLATFORMS_INPUT"], "${{ inputs.platforms }}")
        self.assertLess(planning["steps"].index(plan), planning["steps"].index(named_step(planning, "Resolve locked runtime release")))
        self.assertEqual(planning["outputs"]["package_platforms"],
                         "${{ steps." + plan["id"] + ".outputs.package_platforms }}")

    def test_ready_runtime_reuse_does_not_require_checkout_or_mutations(self):
        job = self.jobs["publish-runtime"]
        for name in ("Check out release source for the publish guard", "Download assembled runtime release",
                     "Revalidate locked Godot ancestry before publishing"):
            self.assertEqual(job_condition(named_step(job, name)), "needs.build-release.outputs.runtime_state=='missing'")
        toolchain, = action_steps(job, "./.github/actions/setup-toolchain")
        self.assertEqual(job_condition(toolchain), "needs.build-release.outputs.runtime_state=='missing'")
        self.assertLess(job["steps"].index(toolchain),
                        job["steps"].index(named_step(job, "Publish immutable runtime release")))
        with tempfile.TemporaryDirectory() as directory:
            result = run_shell(step_script(job, "Publish immutable runtime release"), cwd=directory,
                               env={"RUNTIME_STATE": "ready", "RELEASE_TAG": "runtime-v4.0.0"})
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertIn("Reusing verified public runtime release", result.stdout)

    def test_runtime_pack_consumes_the_explicit_buildctl_output(self):
        job = load_workflow(WORKFLOWS / "build_runtime_pack.yml")["jobs"]["build-runtime-pack"]
        download, = action_steps(job, "actions/download-artifact")
        self.assertEqual(download["with"], {
            "name": "runtime-editor-linux-x86_64",
            "path": "runtime-assets",
        })
        buildctl, = action_steps(job, "./.github/actions/setup-buildctl")
        pack = named_step(job, "Build runtime asset bundle")
        self.assertEqual(pack["env"]["BUILDCTL"], f"${{{{ steps.{buildctl['id']}.outputs.path }}}}")
        self.assertLess(job["steps"].index(buildctl), job["steps"].index(pack))

    def test_artifacts_cross_the_build_boundary_without_renaming(self):
        job = self.build_jobs["assemble-release"]
        download, = action_steps(job, "actions/download-artifact")
        # Minimatch excludes coverage, diagnostics and assembled outputs from retries.
        self.assertEqual(download["with"], {
            "pattern": "{runtime-!(web-*),runtime-web-{threads,minigame,miniprogram},web-release,web-minigame-release,web-miniprogram-release,spx-standalone-*}",
            "path": "artifacts",
        })
        self.assertEqual(step_script(job, "Assemble immutable asset sets"),
                         "python3 .github/scripts/release/assemble.py")
        for upload, consumer in (("Upload assembled runtime release", "publish-runtime"),
                                 ("Upload assembled SPX release", "prepare-spx-release")):
            producer_name = named_step(job, upload)["with"]["name"]
            download, = action_steps(self.jobs[consumer], "actions/download-artifact")
            self.assertEqual(download["with"]["name"], producer_name.replace("needs.plan-release.", "needs.build-release."))
        self.assertEqual(self.jobs["publish-npm"]["with"]["release_artifact"], "web-release")

    def test_release_calls_the_shared_candidate_validation(self):
        call = self.jobs["run-spxbench-suite"]
        self.assertEqual(call["uses"], "./.github/workflows/run_spxbench_suite.yml")
        self.assertEqual(call["with"], {"version": "${{ needs.build-release.outputs.version }}",
                                       "suite_name": "release-regression"})
        self.assertEqual(call["secrets"], {"SPXBENCH_API_TOKEN": "${{ secrets.SPXBENCH_API_TOKEN }}"})
        self.assertEqual(set(self.suite_workflow["on"]), {"workflow_call"})
        interface = self.suite_workflow["on"]["workflow_call"]
        self.assertEqual(set(interface["inputs"]), {"version", "suite_name", "artifact_id", "artifact_run_id", "target_sha"})
        for name in ("version", "suite_name"):
            self.assertEqual(interface["inputs"][name]["type"], "string")
            self.assertEqual(interface["inputs"][name]["required"], "true")
        for name, kind, default in (("artifact_id", "string", ""), ("artifact_run_id", "number", "0"),
                                    ("target_sha", "string", "")):
            self.assertEqual(interface["inputs"][name]["type"], kind)
            self.assertEqual(interface["inputs"][name]["default"], default)
            self.assertNotEqual(interface["inputs"][name].get("required"), "true")
        self.assertEqual(set(interface["secrets"]), set(call["secrets"]))
        self.assertEqual(interface["secrets"]["SPXBENCH_API_TOKEN"]["required"], "true")
        self.assertEqual(self.suite_job["permissions"], {"contents": "read", "actions": "read"})

    def test_web_packages_match_the_release_plan_and_locked_templates(self):
        package = load_workflow(WORKFLOWS / "package_web.yml")["jobs"]["package-web"]
        entries = package["strategy"]["matrix"]["include"]
        lock = json.loads((WORKFLOWS.parent.parent / "internal/release/runtime.lock.json").read_text())
        self.assertCountEqual([entry["zip_file"] for entry in entries], PLATFORM_ASSETS["web"])
        for entry in entries:
            template = entry["runtime_artifact"].removeprefix("runtime-") + ".zip"
            self.assertIn(template, lock["required_assets"])

    def test_candidate_validation_downloads_only_the_normal_web_archive(self):
        job = self.suite_job
        download, = action_steps(job, "actions/download-artifact")
        resolve = named_step(job, "Resolve release Web artifact")
        package = load_workflow(WORKFLOWS / "package_web.yml")["jobs"]["package-web"]
        normal, = (entry for entry in package["strategy"]["matrix"]["include"] if entry["mode"] == "normal")
        self.assertIn(f"artifacts?name={normal['artifact_name']}", resolve["run"])
        self.assertEqual(job_condition(resolve), "inputs.artifact_id==''")
        self.assertEqual(download["with"], {
            "artifact-ids": "${{ inputs.artifact_id || steps.release.outputs.id }}",
            "run-id": "${{ inputs.artifact_run_id || github.run_id }}",
            "github-token": "${{ github.token }}",
            "path": "${{ runner.temp }}/spxbench-candidate",
            "merge-multiple": "true",
        })
        validation = named_step(job, "Run spxbench regression suite")
        checkout, = action_steps(job, "actions/checkout")
        self.assertEqual(checkout["with"], {
            "ref": "${{ github.sha }}",
            "persist-credentials": "false",
        })
        self.assertLess(job["steps"].index(checkout), job["steps"].index(validation))
        self.assertLess(job["steps"].index(resolve), job["steps"].index(download))
        self.assertLess(job["steps"].index(download), job["steps"].index(validation))
        self.assertEqual(validation["run"], "python3 .github/scripts/release/run_spxbench_suite.py")
        self.assertEqual(job["env"]["CANDIDATE_VERSION"],
                         "${{ inputs.version }}-rc.${{ github.run_id }}.${{ github.run_attempt }}")
        self.assertEqual(validation["env"], {
            "SPXBENCH_SUITE_NAME": "${{ inputs.suite_name }}",
            "WEB_ARCHIVE_PATH": "${{ runner.temp }}/spxbench-candidate/spx_web.zip",
            "SPXBENCH_ARTIFACT_ID": download["with"]["artifact-ids"],
            "SPXBENCH_ARTIFACT_RUN_ID": download["with"]["run-id"],
            "CANDIDATE_SHA": "${{ inputs.target_sha || github.sha }}",
            "SPXBENCH_API_TOKEN": "${{ secrets.SPXBENCH_API_TOKEN }}",
        })

    def test_resolves_exactly_one_live_release_artifact_from_current_run(self):
        script = step_script(self.suite_job, "Resolve release Web artifact")
        live = {"name": "web-release", "expired": False, "id": 23}
        other = {**live, "name": "web-minigame-release"}
        expired = {**live, "expired": True}
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            output = root / "outputs"
            write_executable(root / "gh", '#!/bin/sh\n[ "$*" = "api repos/goplus/spx/actions/runs/7/artifacts?name=web-release" ] && cat artifacts.json\n')
            for artifacts, expected in (([other, expired, live], "id=23"), ([live, live], None), ([other, expired], None)):
                with self.subTest(artifacts=artifacts):
                    (root / "artifacts.json").write_text(json.dumps({"artifacts": artifacts}))
                    output.write_text("")
                    result = run_shell(script, cwd=root, env={
                        "PATH": f"{root}:{os.environ['PATH']}", "GITHUB_REPOSITORY": "goplus/spx",
                        "GITHUB_RUN_ID": "7", "GITHUB_OUTPUT": str(output),
                    })
                    self.assertEqual(result.returncode == 0, expected is not None, result.stderr)
                    self.assertEqual(output.read_text().strip(), expected or "")

    def test_internal_build_scheduling_preserves_optional_platforms_and_runtime_reuse(self):
        dependencies = {
            "plan-release": (), "check-source": ("plan-release",),
            "build-engine": ("plan-release", "check-source"),
            "reuse-engine": ("plan-release", "check-source"),
            "build-runtime-pack": ("plan-release", "build-engine", "reuse-engine"),
            "runtime-prerequisites": ("plan-release", "check-source", "build-engine", "reuse-engine", "build-runtime-pack"),
            "assemble-release": ("plan-release", "runtime-prerequisites", "package-web", "package-macos", "package-windows", "package-linux"),
        }
        godot = self.build_jobs["build-engine"]
        self.assertEqual(job_condition(godot), "needs.plan-release.outputs.runtime_state=='missing'&&needs.plan-release.outputs.engine_state=='build'")
        self.assertRegex(godot["uses"], r"^goplus/godot/\.github/workflows/release_builds\.yml@[0-9a-f]{40}$")
        self.assertEqual(self.build_jobs["plan-release"]["outputs"]["native_targets"],
                         "${{ steps.plan.outputs.native_targets }}")
        self.assertEqual(self.build_jobs["package-native"]["with"]["targets"],
                         "${{ needs.plan-release.outputs.native_targets }}")
        for product, selected in (
            ("web", "contains(fromJSON(needs.plan-release.outputs.package_platforms),'web')"),
            ("native", "needs.plan-release.outputs.native_targets!='[]'"),
        ):
            name = f"package-{product}"
            dependencies[name] = ("plan-release", "runtime-prerequisites")
            job = self.build_jobs[name]
            self.assertEqual(job["uses"], f"./.github/workflows/package_{product}.yml")
            self.assertEqual(job_condition(job),
                             "!cancelled()&&needs.runtime-prerequisites.result=='success'&&" + selected)
            self.assertEqual(job["with"]["engine_artifacts"],
                             "${{ needs.plan-release.outputs.runtime_state == 'missing' }}")
        self.assertEqual(set(self.build_jobs), set(dependencies))
        for name, needs in dependencies.items():
            actual = list(job_needs(self.build_jobs[name]))
            if name == "assemble-release":
                # Compare the matrix with the individual platforms required for assembly.
                self.assertIn("package-native", actual)
                actual.remove("package-native")
                actual.extend(f"package-{platform}" for platform in NATIVE_TARGETS)
            self.assertCountEqual(actual, needs, name)

    def test_engine_reuse_keeps_existing_artifact_names_and_provenance(self):
        job = self.build_jobs["reuse-engine"]
        self.assertEqual(job_condition(job),
                         "needs.plan-release.outputs.runtime_state=='missing'&&needs.plan-release.outputs.engine_state=='reuse'")
        verify = named_step(job, "Download and verify source engine")
        self.assertEqual(verify["run"], "python3 .github/scripts/release/reuse_engine.py")
        self.assertEqual(verify["env"]["RUNTIME_MANIFEST"], "${{ needs.plan-release.outputs.engine_manifest }}")
        assemble = named_step(self.build_jobs["assemble-release"], "Assemble immutable asset sets")
        self.assertEqual(assemble["env"]["ENGINE_STATE"], "${{ needs.plan-release.outputs.engine_state }}")
        root = WORKFLOWS.parent.parent
        action = ".github/actions/upload-reused-engine"
        upload, = action_steps(load_workflow(root / action / "action.yml")["runs"], "actions/upload-artifact")
        self.assertEqual(upload["with"], {
            "name": "runtime-${{ inputs.artifact }}",
            "path": "reused-engine/${{ inputs.file || format('{0}.zip', inputs.artifact) }}",
            "if-no-files-found": "error", "retention-days": "14",
        })
        uploads = action_steps(job, "./" + action)
        lock = json.loads((root / "internal/release/runtime.lock.json").read_text())
        expected = [("macos-universal" if name == "macos.zip" else name.removesuffix(".zip"), name)
                    for name in lock["required_assets"] if name != "spx-runtime-assets.zip"]
        expected.append(("engine-provenance", "engine-source-manifest.json"))
        actual = []
        for step in uploads:
            artifact = step["with"]["artifact"]
            actual.append((artifact, step["with"].get("file", artifact + ".zip")))
            self.assertLess(job["steps"].index(verify), job["steps"].index(step))
        self.assertCountEqual(actual, expected)
        pack = self.build_jobs["build-runtime-pack"]
        self.assertEqual(job_condition(pack),
                         "!cancelled()&&needs.plan-release.outputs.runtime_state=='missing'&&"
                         "(needs.build-engine.result=='success'||needs.reuse-engine.result=='success')")
        resolve = named_step(self.build_jobs["plan-release"], "Resolve locked runtime release")
        self.assertEqual(resolve["env"]["REUSE_ENGINE_VERSION"], "${{ inputs.reuse_engine_version }}")
        self.assertIn('--reuse-engine-version "$REUSE_ENGINE_VERSION"', resolve["run"])

    def test_runtime_gate_requires_one_complete_engine_path(self):
        condition = job_condition(self.build_jobs["runtime-prerequisites"])
        statuses = ("success", "failure", "skipped", "cancelled")
        for state, plan, check, build, reuse, pack, cancelled in itertools.product(
                ("ready", "missing", "incompatible"), statuses, statuses,
                statuses, statuses, statuses, (True, False)):
            expression = condition.replace("!cancelled()", str(not cancelled))
            values = {"plan-release.outputs.runtime_state": state,
                      "plan-release.result": plan, "check-source.result": check,
                      "build-engine.result": build, "reuse-engine.result": reuse,
                      "build-runtime-pack.result": pack}
            for key, value in values.items():
                expression = expression.replace("needs." + key, repr(value))
            expression = expression.replace("&&", " and ").replace("||", " or ")
            expected = ((state == "ready" and build == reuse == pack == "skipped") or
                        (state == "missing" and pack == "success" and
                         (build, reuse) in (("success", "skipped"), ("skipped", "success"))))
            expected = expected and not cancelled and plan == check == "success"
            with self.subTest(inputs=values, cancelled=cancelled):
                self.assertEqual(eval(expression, {"__builtins__": {}}), expected)

    def test_publication_scheduling_and_development_isolation(self):
        contract = {
            "build-release": ((), "inputs.operation!='publish-dev-npm'"),
            "run-spxbench-suite": (("build-release",), "!cancelled()&&inputs.operation=='dry-run'&&needs.build-release.result=='success'"),
            "publish-runtime": (("build-release",), "!cancelled()&&inputs.operation!='dry-run'&&needs.build-release.result=='success'"),
            "prepare-spx-release": (("build-release", "publish-runtime"), "!cancelled()&&inputs.operation=='publish-release'&&needs.publish-runtime.result=='success'"),
            "publish-npm": (("build-release", "prepare-spx-release"), "!cancelled()&&inputs.operation=='publish-release'&&needs.prepare-spx-release.result=='success'"),
            "publish-spx-release": (("build-release", "prepare-spx-release", "publish-npm"), "!cancelled()&&inputs.operation=='publish-release'&&needs.publish-npm.result=='success'"),
            "validate-dev-npm": ((), "inputs.operation=='publish-dev-npm'"),
            "publish-dev-npm": (("validate-dev-npm",), "!cancelled()&&inputs.operation=='publish-dev-npm'&&needs.validate-dev-npm.result=='success'"),
        }
        self.assertEqual(set(self.jobs), {*contract, "release-gate"})
        for name, (needs, condition) in contract.items():
            self.assertEqual(job_needs(self.jobs[name]), needs, name)
            self.assertEqual(job_condition(self.jobs[name]), condition, name)

    def test_assembly_requires_successful_prerequisites_and_selected_packages(self):
        job = self.build_jobs["assemble-release"]
        self.assertEqual(job_condition(job), "!cancelled()")
        self.assertEqual(job["env"]["PACKAGE_PLATFORMS"], "${{ needs.plan-release.outputs.package_platforms }}")
        guard = job["steps"][0]
        self.assertNotIn("if", guard)
        self.assertEqual(guard["env"], {"NEEDS_JSON": "${{ toJSON(needs) }}"})

        for selected, packages in (
            ((), ()),
            (("web",), ("package-web",)),
            (("linux",), ("package-native",)),
            (("web", "macos"), ("package-web", "package-native")),
            (tuple(PLATFORM_ASSETS), ("package-web", "package-native")),
        ):
            required = ("plan-release", "runtime-prerequisites", *packages)
            expected = {name: "success" if name in required else "skipped" for name in job_needs(job)}
            assert_gate_results(self, guard, expected, PACKAGE_PLATFORMS=json.dumps(selected))

        all_passed = {name: {"result": "success"} for name in job_needs(job)}
        for invalid in (None, {}, ["unknown"]):
            with self.subTest(platforms=invalid):
                result = run_command([sys.executable, "-c", guard["run"]], env={
                    "NEEDS_JSON": json.dumps(all_passed), "PACKAGE_PLATFORMS": json.dumps(invalid),
                })
                self.assertNotEqual(result.returncode, 0)
                self.assertIn("supported package platforms", result.stderr)

    def test_release_gate_is_operation_aware_and_fail_closed(self):
        gate = self.jobs["release-gate"]
        required = {
            "dry-run": ("build-release", "run-spxbench-suite"),
            "publish-runtime": ("build-release", "publish-runtime"),
            "publish-release": ("build-release", "publish-runtime", "prepare-spx-release", "publish-npm", "publish-spx-release"),
            "publish-dev-npm": ("validate-dev-npm", "publish-dev-npm"),
        }
        terminal_jobs = (*required["publish-release"], "run-spxbench-suite", *required["publish-dev-npm"])
        self.assertEqual(job_needs(gate), terminal_jobs)
        self.assertEqual(job_condition(gate), "!cancelled()")
        step = named_step(gate, "Require the selected operation's terminal jobs")
        self.assertEqual(step["env"], {"OPERATION": "${{ inputs.operation }}", "NEEDS_JSON": "${{ toJSON(needs) }}"})
        self.assertEqual(step["shell"], "python")
        for operation, jobs in required.items():
            success = {job: {"result": "success" if job in jobs else "skipped"} for job in terminal_jobs}
            result = run_command([sys.executable, "-c", step["run"]], env={"OPERATION": operation, "NEEDS_JSON": json.dumps(success)})
            self.assertEqual(result.returncode, 0, result.stderr)
            for job, status in itertools.product(jobs, ("skipped", "failure", "cancelled", None)):
                with self.subTest(operation=operation, job=job, status=status):
                    failed = {**success, job: {"result": status}}
                    result = run_command([sys.executable, "-c", step["run"]], env={"OPERATION": operation, "NEEDS_JSON": json.dumps(failed)})
                    self.assertNotEqual(result.returncode, 0, result.stdout)
        result = run_command([sys.executable, "-c", step["run"]], env={"OPERATION": "unknown", "NEEDS_JSON": "{}"})
        self.assertNotEqual(result.returncode, 0, result.stdout)


class StandaloneWorkflowTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.workflow = load_workflow(WORKFLOWS / "package_native.yml")
        cls.job = cls.workflow["jobs"]["package-native"]

    def test_native_matrix_uses_the_plan_and_isolates_failures(self):
        self.assertNotIn("permissions", self.workflow)
        self.assertNotIn("permissions", self.job)
        self.assertEqual(self.job["strategy"], {
            "fail-fast": "false", "matrix": {"include": "${{ fromJSON(inputs.targets) }}"},
        })
        self.assertEqual(self.job["runs-on"], "${{ matrix.runner }}")

    def test_native_packaging_step_order_and_commands(self):
        steps = self.job["steps"]
        verify_script = "bash .github/scripts/standalone/verify.sh"
        self.assertEqual([step["uses"].split("@")[0] if "uses" in step else step["run"] for step in steps], [
            "actions/checkout", *(["actions/download-artifact"] * 4),
            "./.github/actions/install-linux-dependencies", "msys2/setup-msys2",
            "./.github/actions/setup-toolchain", "./.github/actions/setup-buildctl",
            "bash .github/scripts/standalone/prepare.sh",
            'go run ./.github/cmd/package-standalone --binary "$SPX_EXECUTABLE" --output "$PACKAGE_FILE"',
            verify_script, verify_script, "actions/upload-artifact",
        ])
        checkout, *_, prepare, package, verify, windows, upload = steps
        self.assertEqual(checkout["with"]["persist-credentials"], "false")
        for step in (prepare, package, upload):
            self.assertNotIn("if", step)
        self.assertEqual((prepare["shell"], package["shell"]), ("bash", "bash"))
        self.assertNotIn("ENGINE_ASSET_DIR", prepare["env"])
        self.assertEqual(package["env"]["SPX_EXECUTABLE"], "${{ steps.prepare.outputs.spx-bin }}")
        self.assertEqual((job_condition(verify), verify["shell"]), ("matrix.platform!='windows'", "bash"))
        self.assertEqual((job_condition(windows), windows["shell"]), ("matrix.platform=='windows'", "msys2 {0}"))
        self.assertEqual(windows["env"], verify["env"])
        self.assertEqual(verify["env"]["PLATFORM"], "${{ matrix.platform }}")
        self.assertEqual(verify["env"]["PACKAGE_ARCH"], "${{ matrix.arch }}")
        self.assertEqual(self.job["env"]["PACKAGE_FILE"], "${{ matrix.artifact_name }}.zip")
        self.assertEqual(upload["with"]["name"], "${{ matrix.artifact_name }}")
        self.assertEqual(upload["with"]["path"], "${{ env.PACKAGE_FILE }}")
        self.assertEqual(upload["with"]["if-no-files-found"], "error")

    def test_current_run_downloads_only_the_target_assets(self):
        self.assertEqual(self.job["env"]["ENGINE_ASSET_DIR"], "${{ inputs.engine_artifacts && 'runtime-assets' || '' }}")
        downloads = action_steps(self.job, "actions/download-artifact")
        self.assertEqual({step["with"]["name"]: job_condition(step) for step in downloads}, {
            "runtime-editor-${{ matrix.runtime_target }}": "inputs.engine_artifacts",
            "runtime-${{ matrix.runtime_target }}": "inputs.engine_artifacts",
            "runtime-spx-assets": "inputs.engine_artifacts",
            "runtime-macos-universal": "inputs.engine_artifacts&&matrix.platform=='darwin'",
        })
        for step in downloads:
            self.assertEqual(step["with"]["path"], "${{ env.ENGINE_ASSET_DIR }}")
            self.assertNotIn("continue-on-error", step)

    def test_os_dependencies(self):
        linux, = action_steps(self.job, "./.github/actions/install-linux-dependencies")
        self.assertEqual(job_condition(linux), "matrix.platform=='linux'")
        self.assertEqual(linux["with"]["profile"], "native")
        setup, = action_steps(self.job, "msys2/setup-msys2")
        self.assertEqual(job_condition(setup), "matrix.platform=='windows'")
        self.assertEqual(setup["with"]["path-type"], "inherit")
        self.assertTrue({"unzip", "file", "mingw-w64-x86_64-toolchain"}.issubset(setup["with"]["install"].split()))


if __name__ == "__main__":
    unittest.main()
