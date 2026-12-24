#!/usr/bin/env python3
"""Validate release inputs, runtime reuse, and the selected package targets."""

import json
import os
from pathlib import Path
import string
import sys

PLATFORM_ASSETS = {
    "web": ("spx_web.zip", "spx_web_minigame.zip", "spx_web_miniprogram.zip"),
    "macos": ("spx-standalone-darwin-x64.zip", "spx-standalone-darwin-arm64.zip"),
    "windows": ("spx-standalone-windows-x64.zip",),
    "linux": ("spx-standalone-linux-x64.zip",),
}
NORMALIZE_PLATFORMS = str.maketrans(string.ascii_uppercase, string.ascii_lowercase, string.whitespace)
LOCK = Path("internal/release/runtime.lock.json")


def validate_inputs(env):
    if env["RELEASE_TAG_INPUT"] != env["EXPECTED_RELEASE_TAG"]:
        raise ValueError(f"This commit declares {env['EXPECTED_RELEASE_TAG']}, not {env['RELEASE_TAG_INPUT']}")
    if env["OPERATION_INPUT"] not in ("dry-run", "publish-runtime", "publish-release"):
        raise ValueError(f"Unsupported release operation: {env['OPERATION_INPUT']}")
    if env["OPERATION_INPUT"] != "dry-run" and env["CURRENT_REPOSITORY"] != env["RELEASE_REPOSITORY"]:
        raise ValueError(f"Publishing is locked to {env['RELEASE_REPOSITORY']}, not {env['CURRENT_REPOSITORY']}")


def resolve_platforms(env):
    if env["OPERATION_INPUT"] == "publish-runtime":
        return []
    platforms = env["PLATFORMS_INPUT"].translate(NORMALIZE_PLATFORMS)
    if not platforms:
        raise ValueError("Platforms must not be empty")
    if platforms == "all":
        return list(PLATFORM_ASSETS)
    if env["OPERATION_INPUT"] == "publish-release":
        raise ValueError("Publishing requires platforms=all")
    items = platforms.split(",")
    if "" in items:
        raise ValueError("Platforms must not contain empty values")
    selected = set()
    for platform in items:
        if platform not in PLATFORM_ASSETS:
            raise ValueError(f"Unsupported platform: {platform}")
        if platform in selected:
            raise ValueError(f"Duplicate platform: {platform}")
        selected.add(platform)
    if "web" not in selected:
        raise ValueError("dry-run validates the web build against spxbench; include web in platforms")
    return [platform for platform in PLATFORM_ASSETS if platform in selected]


def plan_inputs(env):
    validate_inputs(env)
    platforms = resolve_platforms(env)
    with Path(env["GITHUB_OUTPUT"]).open("a") as output:
        output.write(f"package_platforms={json.dumps(platforms)}\n")


RUNTIME_SOURCES = {
    ("ready", ""): "published",
    ("missing", "build"): "build-engine",
    ("missing", "reuse"): "reuse-engine",
}


def select_runtime_source(env):
    state = env["RUNTIME_STATE"]
    if state == "incompatible":
        require_published_runtime(env, operation="releasing")
    engine = env["ENGINE_STATE"]
    source = RUNTIME_SOURCES.get((state, engine))
    if source is None:
        raise ValueError(f"Invalid runtime and engine states: {state!r}, {engine!r}")
    with Path(env["GITHUB_OUTPUT"]).open("a") as output:
        output.write(f"runtime_source={source}\n")


def require_published_runtime(env, *, operation="publishing"):
    state = env["RUNTIME_STATE"]
    if state == "ready":
        return
    if state not in ("missing", "incompatible"):
        raise ValueError(f"Unknown runtime state: {state or '<empty>'}")
    reason = env["RUNTIME_REASON"]
    title = "Published runtime required" if state == "missing" else "Runtime version bump required"
    print(f"::error title={title}::{reason}")
    print(f"[error] {reason}", file=sys.stderr)
    if state == "missing":
        raise ValueError("Publish the declared runtime before publishing a development npm package.")
    raise ValueError(f"Run make bump-release SPX_VERSION=v4.x.y RUNTIME_VERSION=x.y.z before {operation}.")


def require_runtime_source(source):
    if source not in RUNTIME_SOURCES.values():
        raise ValueError(f"Invalid runtime source: {source!r}")
    return source


def verify_runtime_prerequisites(env):
    needs = json.loads(env["NEEDS_JSON"])

    def require_result(job, expected="success"):
        result = needs.get(job, {}).get("result", "missing")
        if result != expected:
            raise ValueError(f"{job}: expected {expected}, got {result}")

    require_result("plan-release")
    require_result("check-source")
    source = require_runtime_source(needs["plan-release"].get("outputs", {}).get("runtime_source"))
    for job in ("build-engine", "reuse-engine"):
        require_result(job, "success" if job == source else "skipped")
    print(f"[info] Verified runtime source: {source}")


def summarize_ancestry(env):
    source = require_runtime_source(env["RUNTIME_SOURCE"])
    valid = True
    godot_ref = env["GODOT_REF"]
    if source == "published":
        status = f"not required — {env['RUNTIME_REASON']}"
        ref_commit = "not checked (immutable runtime reuse)"
    else:
        statuses = {
            "ancestor": "verified ancestor — source build is eligible for publication",
            "premerge": "pre-merge candidate — dry-run only; publication is blocked",
        }
        valid = env["ANCESTRY_STATUS"] in statuses
        status = statuses.get(env["ANCESTRY_STATUS"], "verification failed — see the ancestry step log")
        ref_commit = env["GODOT_REF_COMMIT"]
        if not godot_ref or not ref_commit:
            status = "verification failed — verifier returned incomplete identity outputs"
            valid = False
    if not godot_ref:
        godot_ref = json.loads(LOCK.read_text())["godot"]["ref"]
    rows = (
        ("Operation", env["OPERATION_INPUT"]), ("Locked candidate", env["GODOT_COMMIT"]),
        ("Godot repository", env["GODOT_REPOSITORY"]), ("Canonical ref", godot_ref),
        ("Canonical ref commit", ref_commit or "not resolved"),
    )
    summary = ["### Godot source ancestry", "", "| Field | Value |", "| --- | --- |"]
    summary.extend(f"| {name} | `{value}` |" for name, value in rows)
    summary.append(f"| Ancestry policy | {status} |")
    with Path(env["GITHUB_STEP_SUMMARY"]).open("a") as output:
        output.write("\n".join(summary) + "\n")
    return 0 if valid else 1


def validate_dev_target(env):
    expected = json.loads(LOCK.read_text())["release_repository"]
    if env["CURRENT_REPOSITORY"] != expected:
        raise ValueError(f"Development npm publishing is locked to {expected}, not {env['CURRENT_REPOSITORY']}")
    if env["CURRENT_REF"] != "refs/heads/dev":
        raise ValueError(f"Development npm publishing requires refs/heads/dev, not {env['CURRENT_REF']}")
    release_tag = env["RELEASE_TAG_INPUT"]
    if release_tag and release_tag != env["DEFAULT_RELEASE_TAG"]:
        raise ValueError(f"For publish-dev-npm, keep release_tag at {env['DEFAULT_RELEASE_TAG']} or leave it blank")


def main():
    commands = {
        "inputs": plan_inputs,
        "runtime-policy": select_runtime_source,
        "runtime-prerequisites": verify_runtime_prerequisites,
        "ancestry-summary": summarize_ancestry,
        "dev-target": validate_dev_target,
        "dev-runtime-policy": require_published_runtime,
    }
    command = commands.get(sys.argv[1] if len(sys.argv) > 1 else "")
    if command is None:
        print(f"usage: {sys.argv[0]} {{{'|'.join(commands)}}}", file=sys.stderr)
        return 2
    try:
        return command(os.environ) or 0
    except (KeyError, OSError, ValueError) as error:
        print(f"[error] {error}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
