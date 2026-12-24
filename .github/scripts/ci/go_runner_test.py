#!/usr/bin/env python3

import json
import os
from pathlib import Path
import shutil
import sys
import tempfile
import unittest
from unittest.mock import patch

from test_support import SCRIPTS, run_command, write_executable


class GoRunnerTest(unittest.TestCase):
    def setUp(self):
        workspace = tempfile.TemporaryDirectory(prefix="spx test coverage ")
        self.addCleanup(workspace.cleanup)
        self.root = Path(workspace.name).resolve() / "repository"
        scripts = self.root / ".github/scripts/ci"
        scripts.mkdir(parents=True)
        self.native_runner = scripts / "test_go.sh"
        self.suite_runner = scripts / "test_go_coverage.sh"
        for runner in (self.native_runner, self.suite_runner):
            shutil.copy(SCRIPTS / "ci" / runner.name, runner)
        self.output = self.root / "github-output"
        (self.root / "internal" / "cmd" / "codegen").mkdir(parents=True)
        self.log = self.root / "go-calls.jsonl"
        self.bin = Path(workspace.name) / "bin"
        self.bin.mkdir()
        write_executable(
            self.bin / "go",
            f"#!{sys.executable}\n" + r"""import json
import os
import sys
from pathlib import Path

args = sys.argv[1:]
if "coverage_option" in os.environ:
    sys.exit("coverage_option leaked into the Go process")
directory = Path.cwd().relative_to(Path(os.environ["MOCK_ROOT"])).as_posix()
call = {"directory": directory, "args": args}
if os.environ.get("MOCK_CAPTURE_PLATFORM") == "1":
    call.update({key: os.environ.get(key, "") for key in ("GOOS", "GOARCH", "CGO_ENABLED")})
log_path = Path(os.environ["MOCK_LOG"])
with log_path.open("a", encoding="utf-8") as log:
    log.write(json.dumps(call) + "\n")
if len(args) == 2 and args[0] == "env":
    print(os.environ["MOCK_" + args[1]])
elif args == ["list", "./..."]:
    print(os.environ["MOCK_PACKAGES"])
elif args[0] == "test":
    for argument in args[1:]:
        if argument.startswith("-coverprofile="):
            profile = argument.split("=", 1)[1]
            Path(profile).write_text(
                "mode: atomic\n" + directory + "/source.go:1.1,2.1 1 1\n",
                encoding="utf-8",
            )
elif args[0] == "run" and args[1:2] == ["./.github/cmd/compact-coverage"]:
    if len(args) < 3 or not all(Path(path).is_file() for path in args[2:]):
        sys.exit(98)
else:
    sys.exit(99)

# Fail after producing partial output; call numbers start at one.
if len(log_path.read_text(encoding="utf-8").splitlines()) == int(os.environ.get("MOCK_FAIL_CALL", "0")):
    sys.exit(7)
""",
        )

    def run_script(self, packages, *arguments, script=None, expected_status=0, bash_args=(), **environment):
        self.log.unlink(missing_ok=True)
        result = run_command(
            ["bash", *bash_args, str(script or self.native_runner), *arguments],
            cwd=self.bin,
            env={
                "PATH": f"{self.bin}{os.pathsep}{os.environ['PATH']}",
                "MOCK_ROOT": str(self.root),
                "MOCK_LOG": str(self.log),
                "MOCK_GOROOT": "/mock/go root",
                "MOCK_PACKAGES": "\n".join(packages),
                **environment,
            },
        )
        self.assertEqual(result.returncode, expected_status, result.stderr)
        return result

    def recorded_calls(self):
        return [json.loads(line) for line in self.log.read_text(encoding="utf-8").splitlines()]

    def test_coverage_preserves_package_selection_and_test_arguments(self):
        module = "github.com/goplus/spx/v4"
        included = [
            module, f"{module}/fs", f"{module}/testing", f"{module}/tutorials",
            f"{module}/pkg/ispx/internal/pkgextra", "example.com/other/test",
        ]
        excluded = [
            "",
            f"{module}/test", f"{module}/test/project", f"{module}/tutorial",
            f"{module}/tutorial/01-Hello", f"{module}/pkg/ispx/internal/pkg",
            f"{module}/pkg/ispx/internal/pkg/github.com/goplus/spx/v4",
        ]
        arguments = ("-v", "-coverprofile=coverage.out", "-covermode=atomic", "-run", "Test With Spaces")
        for cover in (False, True):
            with self.subTest(cover=cover):
                self.run_script(
                    [*included, *excluded], *(["--cover"] if cover else []), *arguments,
                )
                coverage_options = ["-coverpkg=" + ",".join(included)] if cover else []
                self.assertEqual(self.recorded_calls(), [
                    {"directory": ".", "args": ["list", "./..."]},
                    {"directory": ".", "args": ["test", *coverage_options, *arguments, *included]},
                ])
                self.assertEqual(
                    (self.root / "coverage.out").read_text(encoding="utf-8"),
                    "mode: atomic\n./source.go:1.1,2.1 1 1\n",
                )

    def test_discovery_errors_and_empty_selection_stop_before_testing(self):
        for name, packages, environment, code in (
            ("partial discovery", ["github.com/goplus/spx/v4"], {"MOCK_FAIL_CALL": "1"}, 7),
            ("empty discovery", [], {}, 1),
            ("only excluded packages", ["github.com/goplus/spx/v4/tutorial"], {}, 1),
        ):
            with self.subTest(name=name):
                completed = self.run_script(packages, expected_status=code, **environment)
                self.assertEqual(self.recorded_calls(), [{"directory": ".", "args": ["list", "./..."]}])
                if code == 1:
                    self.assertIn("No Go packages selected for testing", completed.stderr)

    def test_go_test_failure_preserves_exit_code(self):
        module = "github.com/goplus/spx/v4"
        self.run_script([module], "-race", expected_status=7, MOCK_FAIL_CALL="2")
        self.assertEqual(self.recorded_calls(), [
            {"directory": ".", "args": ["list", "./..."]},
            {"directory": ".", "args": ["test", "-race", module]},
        ])

    # Expected report paths and package selections, independent of recorded calls.
    suite_profiles = {
        "macos": {
            "coverage-buildctl-macos.out": [
                "./internal/cmd/buildctl/shared", "./internal/cmd/buildctl/tool", "./internal/cmd/buildctl/runtimecmd",
            ],
            "coverage-command-macos.out": ["./cmd/spx/internal/command"],
            "coverage-launchpack-macos.out": ["./internal/launchpack"],
        },
        "windows": {
            "coverage-buildctl-windows.out": ["./internal/cmd/buildctl/shared", "./internal/cmd/buildctl/tool"],
            "coverage-engine-windows.out": ["./internal/cmd/buildctl/engine"],
            "coverage-fileutil-windows.out": ["./internal/base/fileutil"],
            "coverage-command-windows.out": ["./cmd/spx/internal/command"],
            "coverage-interpsession-windows.out": ["./internal/interpsession"],
            "coverage-runtimebundle-windows.out": ["./internal/runtimebundle"],
            "coverage-launchpack-windows.out": ["./internal/launchpack"],
        },
        "web": {
            "coverage-web.out": [
                ".", "./fs/...", "./internal/core/project",
                "./internal/gdengine/binding/web", "./internal/gdengine/impl",
                "./internal/engine/wrap", "./internal/engine/coroutine", "./internal/engine/platform",
                "./pkg/ispx", "./cmd/ispx",
            ],
            "coverage-web-engine.out": ["./internal/engine"],
        },
        "web-process": {
            "coverage-web-process.out": [
                "./internal/cmd/buildctl/engine", "./internal/base/processsupervisor", "./pkg/launcher", "./internal/launchpack",
            ],
        },
        "tools": {"coverage-tools.out": ["./.github/cmd/..."]},
        "codegen": {"internal/cmd/codegen/coverage.out": ["./..."]},
        "native-386": {"coverage-native-386.out": ["./internal/gdengine/binding/native"]},
        "native": {
            "coverage.out": ["github.com/goplus/spx/v4"],
            "coverage-packmode.out": [".", "./internal/engine"],
        },
    }

    def run_suite(self, suite, *, expected_status=0, bash_args=(), **environment):
        self.output.unlink(missing_ok=True)
        for profile in self.root.rglob("coverage*.out"):
            profile.unlink()
        host = {"macos": "darwin", "windows": "windows"}.get(suite, "linux")
        env = {
            "GITHUB_OUTPUT": str(self.output),
            "COLLECT_COVERAGE": "true",
            "GOOS": "", "GOARCH": "", "CGO_ENABLED": "",
            "MOCK_CAPTURE_PLATFORM": "1",
            "MOCK_GOHOSTOS": host, "MOCK_GOHOSTARCH": "amd64", "MOCK_GOOS": host,
            **environment,
        }
        module = "github.com/goplus/spx/v4"
        return self.run_script([module, f"{module}/test/example"], suite,
                               script=self.suite_runner, expected_status=expected_status, bash_args=bash_args, **env)

    def test_suite_commands_and_coverage_outputs(self):
        all_profiles = [profile for reports in self.suite_profiles.values() for profile in reports]
        self.assertEqual(len(all_profiles), len(set(all_profiles)))
        for suite, reports in self.suite_profiles.items():
            with self.subTest(suite=suite):
                self.run_suite(suite)
                covered = self.recorded_calls()
                self.assert_coverage(suite, reports, covered)
                self.run_suite(suite, COLLECT_COVERAGE="false")
                plain = self.recorded_calls()
                self.assert_same_tests_without_coverage(covered, plain)

                # Replay the verified command lists, failing one command at a time.
                self.assert_command_failures(suite, "true", covered)
                if suite in ("native", "tools"):
                    self.assert_command_failures(suite, "false", plain)

    def assert_coverage(self, suite, reports, calls):
        tests = [call for call in calls if call["args"][0] == "test"]
        self.assertEqual(len(tests), len(reports))
        for call, (profile, packages) in zip(tests, reports.items()):
            self.assert_test_command(call, suite, profile, packages)
        compact = {
            "directory": ".", "args": ["run", "./.github/cmd/compact-coverage", *reports],
            "CGO_ENABLED": "",
            "GOOS": {"macos": "darwin", "windows": "windows"}.get(suite, "linux"), "GOARCH": "amd64",
        }
        self.assertEqual([call for call in calls if call["args"][0] == "run"], [compact])
        self.assertEqual(calls[-1], compact)
        self.assertEqual(self.output.read_text().splitlines(), ["coverage<<COVERAGE_PATHS", *reports, "COVERAGE_PATHS"])
        actual = [profile.relative_to(self.root).as_posix() for profile in self.root.rglob("coverage*.out")]
        self.assertCountEqual(actual, reports)

    def assert_test_command(self, call, suite, profile, packages):
        web = suite.startswith("web")
        target = ("js", "wasm", "") if web else ("", "", "")
        if suite == "native-386":
            target = ("linux", "386", "1")
        args = call["args"]
        self.assertEqual(call["directory"], Path(profile).parent.as_posix())
        self.assertEqual((call["GOOS"], call["GOARCH"], call["CGO_ENABLED"]), target)
        options = [f"-coverprofile={Path(profile).name}", "-covermode=atomic"]
        if web:
            options.append('-exec="/mock/go root/lib/wasm/go_js_wasm_exec"')
        if profile == "coverage-web.out":
            options.append("-timeout=1m")
        if profile == "coverage-packmode.out":
            options.extend(["-tags", "packmode"])
        elif suite in ("native", "codegen"):
            options.append("-coverpkg=" + ",".join(packages))
        elif suite == "tools":
            options.append("-coverpkg=./.github/cmd/...,./internal/release")
        if suite in ("native", "native-386", "tools", "macos", "windows"):
            options.append("-v")
        if suite in ("macos", "windows", "web-process") or profile == "coverage-web-engine.out":
            self.assertIn("-run", args)
            options.extend(["-run", args[args.index("-run") + 1]])
        # Reject extra flags that narrow or skip tests in any suite.
        self.assertCountEqual(args, ["test", *options, *packages])

    def assert_same_tests_without_coverage(self, covered, plain):
        # Keep platform checks and discovery, but skip all post-test compaction work.
        last_test = max(i for i, call in enumerate(covered) if call["args"][0] == "test")
        expected = [
            dict(call, args=[arg for arg in call["args"] if not arg.startswith("-cover")])
            for call in covered[:last_test + 1]
        ]
        self.assertEqual(plain, expected)
        self.assertFalse(self.output.exists())
        self.assertEqual(list(self.root.rglob("coverage*.out")), [])

    def assert_command_failures(self, suite, coverage, calls):
        for index in range(1, len(calls) + 1):
            with self.subTest(suite=suite, coverage=coverage, call=index):
                self.run_suite(suite, expected_status=7, COLLECT_COVERAGE=coverage, MOCK_FAIL_CALL=str(index))
                self.assertEqual(self.recorded_calls(), calls[:index])
                self.assertFalse(self.output.exists())
                if coverage == "false":
                    self.assertEqual(list(self.root.rglob("coverage*.out")), [])

    def test_windows_suite_selects_platform_contracts(self):
        self.run_suite("windows")
        calls = self.recorded_calls()
        cases = {
            "./internal/cmd/buildctl/shared": ["TestDownloadFileReplacesExistingDestination"],
            "./internal/base/fileutil": [
                "TestReplaceRegularFile",
                "TestReplaceRegularFileRejectsDestinationBeforeRenaming",
                "TestReplaceRegularFilePreservesFilesystemErrors",
                "TestReplaceFile", "TestReplaceFilePreservesFilesOnFailure",
                "TestWindowsPath", "TestReplaceFileWindowsLongPaths", "TestReplaceFileWindowsLockedDestination",
                "TestWriteFileAtomicDiscardsPanickedWrite",
            ],
            "./internal/interpsession": [
                "TestPrepareSession",
                "TestReplaceRootFileFailurePreservesDestination",
                "TestReplaceRootFileTemporaryNameCollisions",
                "TestReplaceRootFilePreservesCompetingDestination",
            ],
            "./internal/runtimebundle": [
                "TestCacheDefaultPermissionsProtectNestedFilesAndRepair",
                "TestCacheUsesConfiguredWindowsPermissions",
                "TestWindowsPrivateDACLIsAppliedAtCreation",
                "TestAcquireCreatesProtectedWindowsCache",
                "TestVerifyPrivateSecurityDescriptorUsesBinarySIDs",
                "TestVerifyPrivateSecurityDescriptorAcceptsExpectedForms",
                "TestVerifyPrivateSecurityDescriptorRejectsUnexpectedACL",
                "TestVerifyPrivateSecurityDescriptorRejectsMissingDACL",
            ],
        }
        for package, names in cases.items():
            args, = (call["args"] for call in calls if package in call["args"])
            pattern = args[args.index("-run") + 1]
            for name in names:
                with self.subTest(package=package, name=name):
                    self.assertRegex(name, pattern)

    def test_web_suite_includes_host_independent_engine_tests(self):
        self.run_suite("web")
        engine_test, = [call for call in self.recorded_calls() if "./internal/engine" in call["args"]]
        args = engine_test["args"]
        pattern = args[args.index("-run") + 1]
        for name in ("TestRequestExitStopsManagedCallerOnWeb",
                     "TestResetWebRuntimeCoalescesConcurrentRequests",
                     "TestResetWebRuntimeStopsManagedCaller",
                     "TestResetWebRuntimeWaitsForManagedCallersOnMainThread",
                     "TestDrainAndReleaseGameFinishesCleanupBeforeRelease",
                     "TestSetAssetDirSelectsOneRoot"):
            with self.subTest(name=name):
                self.assertRegex(name, pattern)
        self.assertNotRegex("TestMainStartsAndReleasesBinding", pattern)

    def test_web_compaction_uses_host_with_exported_target(self):
        for suite in ("web", "web-process"):
            with self.subTest(suite=suite):
                self.run_suite(suite, GOOS="js", GOARCH="wasm", MOCK_GOHOSTARCH="arm64")
                calls = self.recorded_calls()
                for call in calls:
                    if call["args"][0] == "test":
                        self.assertEqual((call["GOOS"], call["GOARCH"]), ("js", "wasm"))
                self.assertEqual(calls[-1]["args"][0], "run")
                self.assertEqual((calls[-1]["GOOS"], calls[-1]["GOARCH"]), ("linux", "arm64"))
                self.assertTrue(self.output.exists())

    def test_platform_suites_reject_wrong_host_and_cross_compilation(self):
        for suite, expected in (("macos", "darwin"), ("windows", "windows")):
            for variable in ("MOCK_GOHOSTOS", "MOCK_GOOS"):
                with self.subTest(suite=suite, variable=variable):
                    result = self.run_suite(suite, expected_status=1, **{variable: "linux"})
                    self.assertIn(f"requires a native {expected} runner", result.stderr)
                    self.assertEqual([call["args"] for call in self.recorded_calls()], [
                        ["env", "GOHOSTOS"], ["env", "GOOS"],
                    ])
                    self.assertFalse(self.output.exists())
                    self.assertEqual(list(self.root.rglob("coverage*.out")), [])

    def test_suite_runner_rejects_unknown_suites(self):
        self.run_suite("unknown", expected_status=1)
        self.assertFalse(self.log.exists())
        self.assertFalse(self.output.exists())

    def test_posix_mode_keeps_coverage_flags_and_targets_scoped_to_each_call(self):
        for suite in ("native", "native-386", "web"):
            self.run_suite(suite)
            normal = self.recorded_calls()
            for args, env in ((("-o", "posix"), {}), ((), {"POSIXLY_CORRECT": "1"})):
                with self.subTest(suite=suite, args=args, env=env):
                    self.run_suite(suite, bash_args=args, **env)
                    self.assertEqual(self.recorded_calls(), normal)

    def test_invalid_coverage_settings_stop_before_running_go(self):
        for value in ("", "0", "FALSE", "no", "treu"):
            with self.subTest(value=value):
                result = self.run_suite("tools", expected_status=1, COLLECT_COVERAGE=value)
                self.assertIn("COLLECT_COVERAGE must be true or false", result.stderr)
                self.assertFalse(self.log.exists())
                self.assertFalse(self.output.exists())

    def test_local_runs_default_to_coverage_when_unset(self):
        with patch.dict(os.environ):
            os.environ.pop("COLLECT_COVERAGE", None)
            os.environ.pop("GITHUB_OUTPUT", None)
            self.run_script([], "tools", script=self.suite_runner, MOCK_GOHOSTOS="linux", MOCK_GOHOSTARCH="amd64")
        self.assertEqual(self.recorded_calls()[-1]["args"],
                         ["run", "./.github/cmd/compact-coverage", "coverage-tools.out"])
        self.assertFalse(self.output.exists())
        self.assertTrue((self.root / "coverage-tools.out").is_file())


if __name__ == "__main__":
    unittest.main()
