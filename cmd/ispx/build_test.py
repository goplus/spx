#!/usr/bin/env python3

from concurrent.futures import ThreadPoolExecutor
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest


FAKE_GO = r'''import json
import os
from pathlib import Path
import sys

sdk = Path(__file__).resolve().parents[1]
patched = sdk.name == "patched Go" or (sdk / "rebuilt").is_file()
args = sys.argv[1:]
if args[:1] == ["-C"]:
    os.chdir(args[1])
    args = args[2:]
with Path(os.environ["MOCK_GO_LOG"]).open("a") as log:
    print(args[0], file=log)
if args[:1] == ["env"]:
    # The stock command selects this version only inside the interpreter module.
    in_module = Path.cwd().name in ("ai", "ispx")
    if sdk.name == "patched Go":
        version = os.environ["MOCK_PATCH_VERSION"]
    else:
        version = (sdk / "VERSION").read_text().strip() if in_module or patched else "go1.25.0"
    values = {"GOVERSION": version, "GOFLAGS": os.environ["GOFLAGS"],
              "GOHOSTOS": "linux", "GOHOSTARCH": "amd64",
              "GOROOT": str(sdk) if in_module or patched else "other stock SDK"}
    for key in args[1:]:
        print(values[key])
elif args[:1] == ["run"]:
    if (os.getenv("GOOS") or "linux", os.getenv("GOARCH") or "amd64") != ("linux", "amd64"):
        sys.exit("cannot run the patch tool for a foreign target")
    (Path(args[-1]) / "patched-source").touch()
elif args[:1] == ["tool"]:
    supported = (patched and args[1] in ("compile", "asm")
                 and args[2:] == ["-ifacefuncval", "-V"] and args[1] != os.getenv("MOCK_MISSING_TOOL"))
    sys.exit(0 if supported else 2)
elif args[0] == "build":
    if code := int(os.getenv("MOCK_GO_EXIT", "0")):
        sys.exit(code)
    Path(args[args.index("-o") + 1]).write_text(json.dumps({
        "sdk": str(sdk), "directory": str(Path.cwd()), "args": args,
        "env": {key: os.environ[key] for key in
                ("GOOS", "GOARCH", "GOWORK", "GOTOOLCHAIN", "CGO_ENABLED", "GOROOT", "GOFLAGS")},
    }))
else:
    sys.exit("unexpected command: " + repr(args))
'''


class InterpreterBuildTest(unittest.TestCase):
    def setUp(self):
        workspace = tempfile.TemporaryDirectory(prefix="spx interpreter build ")
        self.addCleanup(workspace.cleanup)
        self.root = Path(workspace.name).resolve()
        self.module = self.root / "cmd/ispx"
        (self.module / "ai").mkdir(parents=True)
        self.script = self.module / "build.sh"
        shutil.copyfile(Path(__file__).with_name("build.sh"), self.script)
        shutil.copy2(Path(__file__).with_name("prepare-patched-go.sh"), self.module)
        toolchain = Path(__file__).resolve().parents[1] / "internal/macos_go_toolchain.sh"
        (self.root / "cmd/internal").mkdir()
        shutil.copy2(toolchain, self.root / "cmd/internal")
        self.output = self.module / "ispx.wasm"
        self.log = self.root / "go-calls"
        for sdk in ("stock Go", "patched Go"):
            go = self.root / sdk / "bin/go"
            go.parent.mkdir(parents=True)
            go.write_text(f"#!{sys.executable}\n" + FAKE_GO)
            go.chmod(0o755)
        stock = self.root / "stock Go"
        (stock / "VERSION").write_text("go1.26.5\n")
        (stock / "src").mkdir()
        (stock / "src/make.bash").write_text(
            'set -e\ntest -f ../patched-source\ntest "$GOTOOLCHAIN" = local\n'
            'if [[ ${MOCK_REBUILD_FAIL:-} == 1 ]]; then exit 13; fi\ntouch ../rebuilt\n'
        )

    def environment(self, **overrides):
        env = dict(os.environ)
        env.pop("SPX_ISPX_PROFILE", None)
        env.pop("SPX_PATCH_GOROOT", None)
        env.pop("PATCHED", None)
        env.update(
            PATH=str(self.root / "stock Go/bin") + os.pathsep + env["PATH"],
            XDG_CACHE_HOME=str(self.root / "cache"),
            MOCK_GO_LOG=str(self.log), MOCK_PATCH_VERSION="go1.26.5", MOCK_GO_EXIT="0",
            MOCK_MISSING_TOOL="", MOCK_REBUILD_FAIL="0",
            GOOS="linux", GOARCH="arm64", GOWORK="off", CGO_ENABLED="0",
            GOTOOLCHAIN="go1.26.2", GOROOT="inherited Go root", GOFLAGS="-buildvcs=false",
        )
        env.update(overrides)
        return env

    def build(self, *args, profile=None, **overrides):
        self.log.unlink(missing_ok=True)
        if profile is not None:
            overrides["SPX_ISPX_PROFILE"] = profile
        return subprocess.run(["bash", str(self.script), *args], cwd=self.root, env=self.environment(**overrides),
                              capture_output=True, text=True)

    def assert_build(self, result, profile, patch_root=None):
        self.assertEqual(result.returncode, 0, result.stderr)
        build = json.loads(self.output.read_text())
        patched = patch_root is not None
        self.assertEqual(build["directory"], str(self.module / ("ai" if profile == "ai" else "")))
        self.assertEqual(build["sdk"], str(patch_root or self.root / "stock Go"))
        self.assertEqual(build["args"][-1], ".")
        self.assertEqual("-tags=goplus.ifacefuncval" in build["args"], patched)
        self.assertEqual(build["env"], {
            "GOOS": "js", "GOARCH": "wasm", "GOWORK": "off", "CGO_ENABLED": "0",
            "GOTOOLCHAIN": "local" if patched else "go1.26.2", "GOFLAGS": "-buildvcs=false",
            "GOROOT": str(patch_root) if patched else "inherited Go root",
        })
        self.assertEqual(list(self.root.rglob("*.wasm")), [self.output])

    def test_profiles_build_from_any_directory(self):
        for profile, args, expected in (
            (None, (), "ai"), ("", (), "ai"), ("base", (), "base"), ("ai", (), "ai"),
            ("unknown", ("--base",), "base"), ("base", ("--ai",), "ai"),
        ):
            with self.subTest(profile=profile, args=args):
                self.assert_build(self.build(*args, profile=profile), expected)
                self.assertEqual(self.log.read_text().splitlines(), ["build"])

    def test_patch_mode_builds_both_profiles(self):
        for profile in ("base", "ai"):
            with self.subTest(profile=profile):
                result = self.build(profile=profile, SPX_PATCH_GOROOT="patched Go")
                self.assert_build(result, profile, self.root / "patched Go")

    def test_explicit_sdk_and_off_switch(self):
        result = self.build("--base", PATCHED="1", SPX_PATCH_GOROOT="patched Go")
        self.assert_build(result, "base", self.root / "patched Go")
        self.assertNotIn("run", self.log.read_text().splitlines())
        result = self.build("--base", PATCHED="0", SPX_PATCH_GOROOT="missing SDK")
        self.assert_build(result, "base")
        self.assertEqual(self.log.read_text().splitlines(), ["build"])
        self.assertNotEqual(self.build("--base", PATCHED="invalid").returncode, 0)

    def test_automatic_sdk_retries_and_is_shared_across_profiles(self):
        self.output.write_text("previous build")
        failed = self.build("--base", PATCHED="1", MOCK_REBUILD_FAIL="1")
        self.assertNotEqual(failed.returncode, 0)
        self.assertEqual(self.output.read_text(), "previous build")
        cache = self.root / "cache"
        self.assertEqual(list(cache.rglob("bin/go")), [])

        first = self.build("--base", PATCHED="1")
        self.assertEqual(first.returncode, 0, first.stderr)
        patch_root = Path(json.loads(self.output.read_text())["sdk"])
        self.assertIn(cache, patch_root.parents)
        self.assertTrue((patch_root / "rebuilt").is_file())
        self.assert_build(first, "base", patch_root)
        self.assert_build(self.build("--ai", PATCHED="1"), "ai", patch_root)
        self.assertNotIn("run", self.log.read_text().splitlines())
        self.assert_build(self.build("--base"), "base")
        (self.root / "stock Go/VERSION").write_text("go1.26.6\n")
        upgraded = self.build("--base", PATCHED="1")
        self.assertEqual(upgraded.returncode, 0, upgraded.stderr)
        self.assertNotEqual(Path(json.loads(self.output.read_text())["sdk"]), patch_root)

    def test_concurrent_preparation_publishes_a_single_sdk(self):
        def prepare():
            result = subprocess.run(["bash", str(self.module / "prepare-patched-go.sh"), "--cached"],
                                    cwd=self.module, env=self.environment(),
                                    capture_output=True, text=True, timeout=20)
            self.assertEqual(result.returncode, 0, result.stderr)
            return Path(result.stdout.strip())

        with ThreadPoolExecutor(max_workers=2) as executor:
            builders = [executor.submit(prepare) for _ in range(2)]
            roots = [builder.result() for builder in builders]
        self.assertEqual(roots[0], roots[1])
        self.assertTrue((roots[0] / "rebuilt").is_file())
        self.assertEqual(list((self.root / "cache").rglob("bin/go")), [roots[0] / "bin/go"])

    def test_prepare_rejects_extra_arguments_before_creating_cache(self):
        result = subprocess.run(["bash", str(self.module / "prepare-patched-go.sh"), "--cached", "extra"],
                                cwd=self.module, env=self.environment(), capture_output=True, text=True)
        self.assertEqual(result.returncode, 2)
        self.assertFalse(self.log.exists())

    def test_invalid_patch_settings_preserve_previous_build(self):
        self.output.write_text("previous build")
        for overrides, message in (
            ({"MOCK_MISSING_TOOL": "compile"}, "compile"),
            ({"MOCK_MISSING_TOOL": "asm"}, "asm"),
            ({"MOCK_PATCH_VERSION": "go1.27.0"}, "must match"),
            ({"GOFLAGS": "-buildvcs=false -tags=custom"}, "-tags"),
        ):
            with self.subTest(overrides=overrides):
                result = self.build(SPX_PATCH_GOROOT="patched Go", **overrides)
                self.assertNotEqual(result.returncode, 0)
                self.assertIn(message, result.stderr)
                self.assertNotIn("build", self.log.read_text().splitlines())
                self.assertEqual(self.output.read_text(), "previous build")

    def test_invalid_profile_or_arguments_do_not_invoke_go(self):
        for args in ((), ("--unknown",), ("",), ("--base", "--ai"), ("--help", "--base")):
            with self.subTest(args=args):
                result = self.build(*args, profile="unknown")
                self.assertEqual(result.returncode, 2, result.stderr)
                self.assertTrue(result.stderr)
                self.assertFalse(self.log.exists())

    def test_base_and_help_work_without_ai(self):
        (self.module / "ai").rmdir()
        for arg in ("-h", "--help"):
            result = self.build(arg, profile="unknown")
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertIn("Usage:", result.stdout)
            self.assertFalse(self.log.exists())
        self.assert_build(self.build("--base"), "base")
        previous_build = self.output.read_bytes()
        self.assertNotEqual(self.build().returncode, 0)
        self.assertEqual(self.output.read_bytes(), previous_build)

    def test_go_build_failure_preserves_the_exit_code(self):
        for profile in ("ai", "base"):
            with self.subTest(profile=profile):
                result = self.build(profile=profile, MOCK_GO_EXIT="7")
                self.assertEqual(result.returncode, 7, result.stderr)
                self.assertFalse(self.output.exists())


if __name__ == "__main__":
    unittest.main()
