#!/usr/bin/env python3

import itertools
import json
import os
from pathlib import Path
import re
import sys
import tempfile
import unittest

from plan import PLATFORM_ASSETS
from test_support import (WORKFLOWS, action_steps, job_condition, job_needs,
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
            "runtime-prerequisites": ("plan-release", "check-source", "build-engine", "reuse-engine"),
            "assemble-release": ("plan-release", "runtime-prerequisites", "package-web", "package-macos", "package-windows", "package-linux"),
        }
        godot = self.build_jobs["build-engine"]
        self.assertEqual(job_condition(godot), "needs.plan-release.outputs.runtime_source=='build-engine'")
        self.assertRegex(godot["uses"], r"^goplus/godot/\.github/workflows/release_builds\.yml@[0-9a-f]{40}$")
        for platform in ("web", "macos", "windows", "linux"):
            name = f"package-{platform}"
            dependencies[name] = ("plan-release", "runtime-prerequisites")
            self.assertEqual(job_condition(self.build_jobs[name]),
                             "!cancelled()&&needs.runtime-prerequisites.result=='success'&&"
                             f"contains(fromJSON(needs.plan-release.outputs.package_platforms),'{platform}')")
            self.assertEqual(self.build_jobs[name]["with"]["engine_artifacts"],
                             "${{ needs.plan-release.outputs.runtime_state == 'missing' }}")
        self.assertEqual(set(self.build_jobs), set(dependencies))
        for name, needs in dependencies.items():
            self.assertEqual(job_needs(self.build_jobs[name]), needs, name)

    def test_engine_reuse_keeps_existing_artifact_names_and_provenance(self):
        job = self.build_jobs["reuse-engine"]
        self.assertEqual(job_condition(job),
                         "needs.plan-release.outputs.runtime_source=='reuse-engine'")
        verify = named_step(job, "Download and verify source engine")
        self.assertEqual(verify["run"], "python3 .github/scripts/release/reuse_engine.py")
        self.assertEqual(verify["env"]["RUNTIME_MANIFEST"], "${{ needs.plan-release.outputs.engine_manifest }}")
        assemble = named_step(self.build_jobs["assemble-release"], "Assemble immutable asset sets")
        self.assertEqual(assemble["env"]["RUNTIME_SOURCE"], "${{ needs.plan-release.outputs.runtime_source }}")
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
        resolve = named_step(self.build_jobs["plan-release"], "Resolve locked runtime release")
        self.assertEqual(resolve["env"]["REUSE_ENGINE_VERSION"], "${{ inputs.reuse_engine_version }}")
        self.assertIn('--reuse-engine-version "$REUSE_ENGINE_VERSION"', resolve["run"])

    def test_runtime_source_controls_the_ancestry_check(self):
        plan = self.build_jobs["plan-release"]
        source = named_step(plan, "Enforce runtime reuse policy")
        for state in ("runtime_state", "engine_state"):
            self.assertEqual(source["env"][state.upper()], "${{ steps.runtime.outputs." + state + " }}")
        output = f"steps.{source['id']}.outputs.runtime_source"
        self.assertEqual(plan["outputs"]["runtime_source"], "${{ " + output + " }}")
        summary = named_step(plan, "Summarize locked Godot source ancestry")
        self.assertEqual(summary["env"]["RUNTIME_SOURCE"], plan["outputs"]["runtime_source"])
        ancestry = named_step(plan, "Verify locked Godot source ancestry")
        self.assertEqual(job_condition(ancestry), f"{output}!='published'")
        self.assertIn("${{ inputs.operation == 'dry-run' && '--allow-premerge-candidate' || '' }}", ancestry["run"])

    def test_build_checkout_does_not_persist_credentials(self):
        for name, job in self.build_jobs.items():
            if "steps" in job:
                checkout, = action_steps(job, "actions/checkout")
                self.assertEqual(checkout["with"]["persist-credentials"], "false", name)

    def runtime_guard(self):
        job = self.build_jobs["runtime-prerequisites"]
        command = "python3 .github/scripts/release/plan.py runtime-prerequisites"
        guard, = (step for step in job["steps"] if step.get("run") == command)
        return job, guard

    def test_runtime_pack_requires_the_planned_engine_jobs(self):
        job, guard = self.runtime_guard()
        self.assertEqual(job_condition(job), "!cancelled()")
        self.assertNotIn("continue-on-error", job)
        pack_steps = job["steps"][job["steps"].index(guard) + 1:]
        self.assertEqual(guard["env"], {"NEEDS_JSON": "${{ toJSON(needs) }}"})
        self.assertNotIn("if", guard)
        self.assertNotIn("continue-on-error", guard)
        for step in pack_steps:
            self.assertNotIn("continue-on-error", step)
            self.assertEqual(job_condition(step), "needs.plan-release.outputs.runtime_source!='published'")

        download, = action_steps(job, "actions/download-artifact")
        install, = action_steps(job, "./.github/actions/install-linux-dependencies")
        toolchain, = action_steps(job, "./.github/actions/setup-toolchain")
        buildctl, = action_steps(job, "./.github/actions/setup-buildctl")
        pack = named_step(job, "Build runtime asset bundle")
        upload, = action_steps(job, "actions/upload-artifact")
        order = [pack_steps.index(step) for step in (download, install, toolchain, buildctl, pack, upload)]
        self.assertEqual(order, sorted(order))
        self.assertIs(pack_steps[-1], upload)
        self.assertEqual(download["with"], {"name": "runtime-editor-linux-x86_64", "path": "runtime-assets"})
        self.assertEqual(pack["env"]["BUILDCTL"], f"${{{{ steps.{buildctl['id']}.outputs.path }}}}")
        self.assertEqual(upload["with"]["name"], "runtime-spx-assets")
        self.assertEqual(upload["with"]["if-no-files-found"], "error")

    def test_runtime_guard_runs_with_only_the_plan_script(self):
        job, guard = self.runtime_guard()
        checkout, = action_steps(job, "actions/checkout")
        self.assertLess(job["steps"].index(checkout), job["steps"].index(guard))
        self.assertNotIn("if", checkout)
        self.assertEqual(checkout["with"]["sparse-checkout-cone-mode"], "false")
        self.assertEqual(" ".join(checkout["with"]["sparse-checkout"].split()),
                         "${{ needs.build-engine.result != 'success' && needs.reuse-engine.result != 'success' "
                         "&& '/.github/scripts/release/plan.py' || '' }}")
        with tempfile.TemporaryDirectory() as directory:
            script = Path(directory) / ".github/scripts/release/plan.py"
            script.parent.mkdir(parents=True)
            script.write_bytes(Path(__file__).with_name("plan.py").read_bytes())

            def run_guard(source, **results):
                states = {"plan-release": "success", "check-source": "success",
                          "build-engine": "skipped", "reuse-engine": "skipped", **results}
                needs = {name: {"result": status} for name, status in states.items()}
                needs["plan-release"]["outputs"] = {"runtime_source": source}
                return run_shell(guard["run"], cwd=directory, env={"NEEDS_JSON": json.dumps(needs), "PYTHONPATH": ""})

            published = run_guard("published")
            self.assertEqual(published.returncode, 0, published.stderr)
            # A failed guard must prevent every subsequent pack step.
            for name, status in itertools.product(job_needs(job), ("failure", "skipped", "cancelled")):
                with self.subTest(job=name, status=status):
                    source = name if name.endswith("-engine") else "published"
                    result = run_guard(source, **{name: status})
                    self.assertEqual(result.returncode, 1, result.stderr)
                    self.assertIn(f"{name}: expected success, got {status}", result.stderr)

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
        self.assertEqual(guard["shell"], "python")
        self.assertEqual(guard["env"], {"NEEDS_JSON": "${{ toJSON(needs) }}"})

        def run_guard(needs, platforms):
            return run_command([sys.executable, "-c", guard["run"]], env={
                "NEEDS_JSON": json.dumps(needs), "PACKAGE_PLATFORMS": json.dumps(platforms),
            })

        platforms = ("web", "macos", "windows", "linux")
        for selected in ((), ("linux",), platforms):
            required = ("plan-release", "runtime-prerequisites", *(f"package-{p}" for p in selected))
            needs = {name: {"result": "success" if name in required else "skipped"} for name in job_needs(job)}
            self.assertEqual(run_guard(needs, selected).returncode, 0)
            for name, result in itertools.product(required, ("failure", "skipped", "cancelled", None)):
                with self.subTest(selected=selected, job=name, result=result):
                    failed = needs.copy()
                    if result is None:
                        del failed[name]
                    else:
                        failed[name] = {"result": result}
                    completed = run_guard(failed, selected)
                    self.assertNotEqual(completed.returncode, 0)
                    self.assertIn(name, completed.stderr)
        for invalid in (None, {}, ["unknown"]):
            with self.subTest(platforms=invalid):
                result = run_guard({name: {"result": "success"} for name in job_needs(job)}, invalid)
                self.assertNotEqual(result.returncode, 0)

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
    def test_windows_verifier_uses_msys2_and_keeps_toolchain_on_path(self):
        job = load_workflow(WORKFLOWS / "package_windows.yml")["jobs"]["package-windows"]
        setup, = action_steps(job, "msys2/setup-msys2")
        package, = action_steps(job, "./.github/actions/package-standalone")
        self.assertLess(job["steps"].index(setup), job["steps"].index(package))
        action = load_workflow(WORKFLOWS.parent / "actions/package-standalone/action.yml")
        verify = named_step(action["runs"], "Verify standalone release package")
        self.assertEqual(verify["shell"], "${{ runner.os == 'Windows' && 'msys2 {0}' || 'bash' }}")
        self.assertEqual(setup["with"]["path-type"], "inherit")
        self.assertTrue({"unzip", "file"}.issubset(setup["with"]["install"].split()))

    def test_platform_jobs_keep_their_native_boundaries(self):
        for platform, target in (("linux", "linux"), ("macos", "darwin"), ("windows", "windows")):
            job = load_workflow(WORKFLOWS / f"package_{platform}.yml")["jobs"][f"package-{platform}"]
            action, = action_steps(job, "./.github/actions/package-standalone")
            self.assertEqual(action["with"]["platform"], target)
            self.assertIn("engine-asset-dir", action["with"])
            self.assertIn("artifact-name", action["with"])
            if platform == "macos":
                self.assertEqual({row["arch_name"] for row in job["strategy"]["matrix"]["include"]}, {"x64", "arm64"})
            else:
                self.assertNotIn("strategy", job)


if __name__ == "__main__":
    unittest.main()
