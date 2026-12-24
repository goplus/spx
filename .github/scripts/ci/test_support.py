"""Small test helpers shared by CI, release, and npm contract tests."""

import json
import os
from pathlib import Path
import subprocess
import sys

import yaml

SCRIPTS = Path(__file__).resolve().parents[1]
REPO_ROOT = SCRIPTS.parents[1]
WORKFLOWS = SCRIPTS.parent / "workflows"


def load_workflow(path):
    # BaseLoader preserves GitHub's `on` key and string-valued action inputs.
    return yaml.load(path.read_text(encoding="utf-8"), Loader=yaml.BaseLoader)


def run_command(command, *, cwd=None, env=None, check=False):
    return subprocess.run(command, cwd=cwd, env={**os.environ, **(env or {})},
                          capture_output=True, text=True, check=check)


def run_shell(script, *, cwd=None, env=None):
    return run_command(["bash", "-euo", "pipefail", "-c", script], cwd=cwd, env=env)


def write_executable(path, content):
    path.write_text(content, encoding="utf-8")
    path.chmod(0o755)


def job_needs(job):
    needs = job.get("needs", [])
    return tuple(needs if isinstance(needs, list) else [needs])


def job_condition(job):
    return "".join(job.get("if", "").replace("${{", "").replace("}}", "").split())


def named_step(job, name):
    return next(step for step in job["steps"] if step.get("name") == name)


def step_script(job, name):
    return named_step(job, name)["run"]


def action_steps(job, action):
    return [step for step in job["steps"] if step.get("uses", "").split("@")[0] == action]


def assert_gate_results(test, step, expected, **inputs):
    """Run an inline Python gate, then change one dependency at a time."""
    def run(needs):
        return run_command([sys.executable, "-c", step["run"]],
                           env={**inputs, "NEEDS_JSON": json.dumps(needs)})

    test.assertEqual(step["shell"], "python")
    valid = {job: {"result": status} for job, status in expected.items()}
    passed = run(valid)
    test.assertEqual(passed.returncode, 0, passed.stderr)
    statuses = ("success", "failure", "skipped", "cancelled", "", None)
    for job, required in expected.items():
        cases = [{"result": status} for status in statuses if status != required]
        for value in [*cases, {}, None]:
            with test.subTest(**inputs, job=job, value=value):
                invalid = valid.copy()
                if value is None:
                    del invalid[job]
                else:
                    invalid[job] = value
                result = run(invalid)
                test.assertNotEqual(result.returncode, 0, result.stdout)
                actual = (value or {}).get("result", "missing")
                test.assertIn(f"{job}: expected {required}, got {actual}", result.stderr)
