#!/usr/bin/env python3
"""Select the Web runtime and verify the jobs required for that source."""

import json
import os
import sys

SOURCE_BY_STATE = {"ready": "published", "missing": "module", "incompatible": "module"}
SOURCE_BY_JOB = {
    "build-web-from-release": "published",
    "test-godot-module": "module",
    "build-web-from-module": "module",
}


def select_web_runtime(env):
    state = env["RUNTIME_STATE"]
    source = SOURCE_BY_STATE.get(state)
    if source is None:
        raise ValueError(f"Unknown runtime state: {state or '<empty>'}")
    reason = env["RUNTIME_REASON"]
    output_path = env["GITHUB_OUTPUT"]
    summary_path = env["GITHUB_STEP_SUMMARY"]
    with open(output_path, "a") as output, open(summary_path, "a") as summary:
        print(f"runtime_source={source}", file=output)
        print(f"### Web runtime\n\n- State: `{state}`\n- Source: `{source}`\n- Reason: {reason}", file=summary)


def verify_ci_jobs(needs):
    def require_result(job, expected="success"):
        actual = needs.get(job, {}).get("result", "missing")
        if actual != expected:
            raise ValueError(f"{job}: expected {expected}, got {actual}")

    for job in ("check-source", "build-go", "resolve-runtime"):
        require_result(job)

    source = needs["resolve-runtime"].get("outputs", {}).get("runtime_source")
    if source not in SOURCE_BY_JOB.values():
        raise ValueError(f"Invalid runtime source: {source!r}")
    for job, required_source in SOURCE_BY_JOB.items():
        require_result(job, "success" if source == required_source else "skipped")
    return source


if __name__ == "__main__":
    try:
        if sys.argv[1:] == ["select"]:
            select_web_runtime(os.environ)
        elif sys.argv[1:] == ["check"]:
            source = verify_ci_jobs(json.loads(os.environ["NEEDS_JSON"]))
            print(f"[ok] Verified CI jobs for Web runtime: {source}")
        else:
            sys.exit("usage: runtime_policy.py select|check")
    except (KeyError, ValueError) as error:
        sys.exit(f"[error] {error}")
