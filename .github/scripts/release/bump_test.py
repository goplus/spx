#!/usr/bin/env python3

import shutil
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from unittest import mock

from release import bump
from runtime import build_contract as contract
from runtime import lock_snapshot
from test_support import REPO_ROOT, SCRIPTS, WORKFLOWS, load_workflow


def accept_validation(*_):
    return None


def snapshot_files(directory):
    return {path: path.read_bytes() for path in Path(directory).rglob("*") if path.is_file()}


class ReleaseBumpTest(unittest.TestCase):
    def test_cli_resolves_its_runtime_modules_without_pythonpath(self):
        with tempfile.TemporaryDirectory() as directory:
            result = subprocess.run(
                [sys.executable, "-I", str(SCRIPTS / "release/bump.py"), "--help"],
                cwd=directory, capture_output=True, text=True,
            )
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("SPX_VERSION", result.stdout)
        self.assertIn("--snapshot-directory", result.stdout)

    def next_patch(self, version):
        prefix = "v" if version.startswith("v") else ""
        major, minor, patch, _ = bump.parse_semver(
            version,
            "fixture version",
            require_spx_major=bool(prefix),
        )
        return f"{prefix}{major}.{minor}.{patch + 1}"

    def fixture(self, directory):
        root = Path(directory)
        lock_path = root / "runtime.lock.json"
        current_path = root / "current_spx_version.go"
        release_meta_path = root / "release_meta.go"
        workflow_path = root / "release.yml"
        snapshot_directory = root / "runtime_locks"
        snapshot_directory.mkdir()
        shutil.copyfile(WORKFLOWS / "release.yml", workflow_path)
        for path in (lock_path, current_path, release_meta_path):
            shutil.copyfile(REPO_ROOT / "internal/release" / path.name, path)
        lock = contract.load_runtime_lock(lock_path)
        inputs = load_workflow(workflow_path)["on"]["workflow_dispatch"]["inputs"]
        current_snapshot = snapshot_directory / f"{lock['runtime_version']}.json"
        shutil.copyfile(lock_path, current_snapshot)
        historical_snapshot = snapshot_directory / "1.0.0.json"
        historical_snapshot.write_bytes(b"immutable historical snapshot\n")
        return {
            "lock": lock_path,
            "current": current_path,
            "meta": release_meta_path,
            "workflow": workflow_path,
            "snapshots": snapshot_directory,
            "current_snapshot": current_snapshot,
            "historical_snapshot": historical_snapshot,
            "current_spx_version": inputs["release_tag"]["default"],
            "current_runtime_version": lock["runtime_version"],
            "current_runtime_abi": lock["runtime_abi"],
        }

    def bump(
        self, paths, spx_version=None, runtime_version=None, runtime_abi=None,
        *, post_write_validator=accept_validation,
    ):
        spx_version = spx_version or self.next_patch(paths["current_spx_version"])
        runtime_version = runtime_version or self.next_patch(
            paths["current_runtime_version"]
        )
        return bump.bump_release(
            spx_version,
            runtime_version,
            runtime_abi,
            lock_path=paths["lock"],
            snapshot_directory=paths["snapshots"],
            current_spx_version_path=paths["current"],
            release_meta_path=paths["meta"],
            release_workflow_path=paths["workflow"],
            release_guard=accept_validation,
            post_write_validator=post_write_validator,
        )

    def test_bump_archives_current_mapping_and_creates_snapshot(self):
        with tempfile.TemporaryDirectory() as directory:
            paths = self.fixture(directory)
            old_snapshot = paths["current_snapshot"].read_bytes()

            result = self.bump(paths)

            new_spx_version = self.next_patch(paths["current_spx_version"])
            new_runtime_version = self.next_patch(paths["current_runtime_version"])
            self.assertEqual(result["previous_spx_version"], paths["current_spx_version"])
            self.assertEqual(result["spx_version"], new_spx_version)
            inputs = load_workflow(paths["workflow"])["on"]["workflow_dispatch"]["inputs"]
            self.assertEqual(inputs["release_tag"]["default"], new_spx_version)
            self.assertEqual(
                result["previous_runtime_version"], paths["current_runtime_version"]
            )
            self.assertEqual(result["runtime_version"], new_runtime_version)
            updated_lock = contract.load_runtime_lock(paths["lock"])
            self.assertEqual(updated_lock["runtime_version"], new_runtime_version)
            self.assertEqual(updated_lock["runtime_abi"], paths["current_runtime_abi"])
            self.assertEqual(
                paths["current"].read_text(encoding="utf-8").count(
                    f'const currentSPXVersion = "{new_spx_version}"'
                ),
                1,
            )
            self.assertIn(
                f'{{spxVersion: "{paths["current_spx_version"]}", '
                f'runtimeVersion: "{paths["current_runtime_version"]}"}}',
                paths["meta"].read_text(encoding="utf-8"),
            )
            target_snapshot = paths["snapshots"] / f"{new_runtime_version}.json"
            self.assertEqual(target_snapshot.read_bytes(), paths["lock"].read_bytes())
            self.assertEqual(paths["current_snapshot"].read_bytes(), old_snapshot)
            self.assertEqual(
                paths["historical_snapshot"].read_bytes(),
                b"immutable historical snapshot\n",
            )
            self.assertEqual(
                lock_snapshot.check_snapshot(paths["lock"], paths["snapshots"]),
                target_snapshot,
            )

    def test_bump_can_raise_runtime_abi(self):
        with tempfile.TemporaryDirectory() as directory:
            paths = self.fixture(directory)
            new_abi = paths["current_runtime_abi"] + 1
            self.bump(paths, runtime_abi=new_abi)
            self.assertEqual(
                contract.load_runtime_lock(paths["lock"])["runtime_abi"], new_abi
            )

    def test_bump_rejects_invalid_target_versions_without_writing(self):
        with tempfile.TemporaryDirectory() as directory:
            paths = self.fixture(directory)
            next_spx = self.next_patch(paths["current_spx_version"])
            next_runtime = self.next_patch(paths["current_runtime_version"])
            originals = snapshot_files(directory)
            cases = (
                (paths["current_spx_version"], next_runtime),
                ("v2.9.0", next_runtime),
                ("v3.99.0", next_runtime),
                ("v5.0.0", next_runtime),
                (next_spx[1:], next_runtime),
                (next_spx, paths["current_runtime_version"]),
            )
            for spx_version, runtime_version in cases:
                with self.subTest(spx_version=spx_version, runtime_version=runtime_version):
                    with self.assertRaises(bump.ReleaseBumpError):
                        self.bump(paths, spx_version, runtime_version)
                    self.assertEqual(snapshot_files(directory), originals)

    def test_bump_rejects_invalid_release_tag_defaults_without_writing(self):
        with tempfile.TemporaryDirectory() as directory:
            paths = self.fixture(directory)
            workflow_path = paths["workflow"]
            workflow = workflow_path.read_text(encoding="utf-8")
            current = paths["current_spx_version"]
            default = next(
                line for line in workflow.splitlines()
                if line.lstrip().startswith("default:") and current in line
            )
            stale = default.replace(current, "v3.2.0")
            cases = {
                "stale": stale,
                "commented": default.replace("default:", "# default:"),
                "duplicate": f"{default}\n{stale}",
            }
            for case, replacement in cases.items():
                with self.subTest(case=case):
                    workflow_path.write_text(workflow.replace(default, replacement), encoding="utf-8")
                    originals = snapshot_files(directory)
                    with self.assertRaises(bump.ReleaseBumpError):
                        self.bump(paths)
                    self.assertEqual(snapshot_files(directory), originals)

    def test_bump_refuses_existing_target_snapshot_without_writing(self):
        with tempfile.TemporaryDirectory() as directory:
            paths = self.fixture(directory)
            target_runtime = self.next_patch(paths["current_runtime_version"])
            target = paths["snapshots"] / f"{target_runtime}.json"
            target.write_bytes(b"existing immutable bytes\n")
            originals = snapshot_files(directory)

            with self.assertRaisesRegex(bump.ReleaseBumpError, "refusing to replace"):
                self.bump(paths)

            self.assertEqual(snapshot_files(directory), originals)

    def test_bump_rolls_back_failed_or_interrupted_validation(self):
        for failure in (bump.ReleaseBumpError("catalog rejected"), KeyboardInterrupt()):
            with self.subTest(failure=type(failure).__name__), tempfile.TemporaryDirectory() as directory:
                paths = self.fixture(directory)
                originals = snapshot_files(directory)
                validator = mock.Mock(side_effect=failure)
                with self.assertRaises(type(failure)):
                    self.bump(paths, post_write_validator=validator)
                validator.assert_called_once_with(paths["lock"], paths["snapshots"])
                self.assertEqual(snapshot_files(directory), originals)

    def test_bump_rejects_non_increasing_abi_without_writing(self):
        for offset in (0, -1):
            with self.subTest(offset=offset), tempfile.TemporaryDirectory() as directory:
                paths = self.fixture(directory)
                originals = snapshot_files(directory)
                with self.assertRaisesRegex(bump.ReleaseBumpError, "must be greater"):
                    self.bump(paths, runtime_abi=paths["current_runtime_abi"] + offset)
                self.assertEqual(snapshot_files(directory), originals)

    def test_semver_prerelease_order_is_canonical(self):
        bump.require_newer_version(
            "v4.0.0-rc.1",
            "v4.0.0",
            "SPX version",
            require_spx_major=True,
        )
        with self.assertRaises(bump.ReleaseBumpError):
            bump.require_newer_version(
                "2.5.0",
                "2.5.0+rebuilt",
                "runtime version",
            )
        with self.assertRaises(bump.ReleaseBumpError):
            bump.parse_semver("2.5.0-rc.01", "runtime version")

    def test_semver_precedence_handles_numeric_and_identifier_boundaries(self):
        versions = (
            "1.0.0-alpha", "1.0.0-alpha.1", "1.0.0-alpha.beta",
            "1.0.0-beta", "1.0.0-beta.2", "1.0.0-beta.11",
            "1.0.0-rc.1", "1.0.0", "1.0.1", "1.1.0", "2.0.0",
        )
        for left, right in zip(versions, versions[1:]):
            with self.subTest(left=left, right=right):
                parsed_left = bump.parse_semver(left, "version")
                parsed_right = bump.parse_semver(right, "version")
                self.assertEqual(bump.compare_semver(parsed_left, parsed_right), -1)
                self.assertEqual(bump.compare_semver(parsed_right, parsed_left), 1)
                self.assertEqual(bump.compare_semver(parsed_left, parsed_left), 0)

    def test_release_boundary_requires_public_current_and_unused_targets(self):
        repository = "goplus/spx"
        versions = ("v3.3.0", "3.0.0", "v4.0.0", "4.0.0")
        current_tags = (versions[0], f"runtime-v{versions[1]}")
        target_tags = (versions[2], f"runtime-v{versions[3]}")
        current_values = {}
        for tag in current_tags:
            current_values[bump.github_release_endpoint(repository, tag)] = {
                "tag_name": tag, "draft": False,
            }
            current_values[bump.github_tag_endpoint(repository, tag)] = {
                "ref": f"refs/tags/{tag}",
            }

        def verify(values):
            client = mock.Mock()
            client.get.side_effect = lambda endpoint, allow_missing: values.get(endpoint)
            bump.verify_release_boundary(repository, *versions, github_client=client)
            return client

        client = verify(current_values)
        self.assertEqual(client.get.call_count, 8)
        self.assertTrue(all(call.kwargs == {"allow_missing": True} for call in client.get.call_args_list))
        for tag in current_tags:
            release_endpoint = bump.github_release_endpoint(repository, tag)
            tag_endpoint = bump.github_tag_endpoint(repository, tag)
            for endpoint, value, error in (
                (release_endpoint, None, "not public"),
                (release_endpoint, {"tag_name": tag, "draft": True}, "not public"),
                (release_endpoint, {"tag_name": "wrong", "draft": False}, "returned tag"),
                (tag_endpoint, None, "no exact Git reference"),
                (tag_endpoint, {"ref": "refs/heads/main"}, "no exact Git reference"),
            ):
                with self.subTest(tag=tag, value=value), self.assertRaisesRegex(bump.ReleaseBumpError, error):
                    verify({**current_values, endpoint: value})
        for tag in target_tags:
            for endpoint in (
                bump.github_release_endpoint(repository, tag),
                bump.github_tag_endpoint(repository, tag),
            ):
                with self.subTest(occupied=endpoint), self.assertRaisesRegex(bump.ReleaseBumpError, "already exists"):
                    verify({**current_values, endpoint: {}})

    def test_github_client_distinguishes_missing_from_failed_requests(self):
        cases = (
            (0, '{"draft": false}', "", False, {"draft": False}),
            (1, "", "HTTP 404: Not Found", True, None),
            (1, "", "HTTP 404: Not Found", False, "request failed"),
            (1, "", "HTTP 403: Forbidden", True, "request failed"),
            (0, "not JSON", "", True, "invalid JSON"),
        )
        for code, stdout, stderr, allow_missing, expected in cases:
            with self.subTest(code=code, stderr=stderr, allow_missing=allow_missing), mock.patch.object(
                bump.subprocess, "run",
                return_value=subprocess.CompletedProcess([], code, stdout, stderr),
            ):
                if isinstance(expected, str):
                    with self.assertRaisesRegex(bump.ReleaseBumpError, expected):
                        bump.GitHubClient().get("/test", allow_missing=allow_missing)
                else:
                    self.assertEqual(bump.GitHubClient().get("/test", allow_missing=allow_missing), expected)
        for failure, message in (
            (FileNotFoundError(), "CLI 'gh' is required"),
            (subprocess.TimeoutExpired("gh", 30), "timed out"),
        ):
            with self.subTest(failure=type(failure).__name__), mock.patch.object(
                bump.subprocess, "run", side_effect=failure,
            ), self.assertRaisesRegex(bump.ReleaseBumpError, message):
                bump.GitHubClient().get("/test")


if __name__ == "__main__":
    unittest.main()
