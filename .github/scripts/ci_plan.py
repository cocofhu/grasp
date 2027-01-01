#!/usr/bin/env python3
"""Select CI jobs before allocating runners and check their results at fan-in."""

import json
import os
import subprocess
import sys
from fnmatch import fnmatchcase


def changed_paths():
    # pull_request checks out the proposed merge. Its first parent is the base.
    # With depth 2 we can read both trees without downloading file contents.
    commit_and_parents = subprocess.check_output(["git", "rev-list", "-1", "--parents", "HEAD"]).split()
    if len(commit_and_parents) != 3:
        return set()  # Unknown base: run the full suite.
    # Keep both sides of a move, even when only the old path matched.
    diff = subprocess.check_output(["git", "diff", "--no-renames", "--name-only", "-z", "HEAD^1", "HEAD", "--"])
    return {os.fsdecode(path) for path in diff.split(b"\0") if path}


def plan(paths):
    full = not paths or bool(paths & {".github/workflows/ci.yml", ".github/scripts/ci_plan.py"})

    def changed(*patterns):
        # All patterns are exact paths or recursive directory prefixes.
        return full or any(fnmatchcase(path, pattern) for pattern in patterns for path in paths)

    link = changed("sandbox-gateway/link/**")
    server = link or changed(
        "cmd/**", "internal/**", "kernel/**", "profiles/**", "plugins/**", "deploy/**", "scripts/**",
        "architecture.json", "go.mod", "go.sum", "docs/reference/CONFIGURATION.md", "web/src/data/**",
    )
    gateway = link or changed(
        "start.sh", "compose.release.yaml", "docker-compose.yml",
        "sandbox-gateway/scripts/gateway_fixture.py", "sandbox-gateway/gateway/**",
    )
    sandbox = link or changed("sandbox-gateway/sandbox/**")
    image = server or sandbox or changed(
        "web/**", ".github/scripts/trivy-image.sh", ".github/trivy-server-ignore.yaml", ".dockerignore",
    )
    bindings = changed(
        "cmd/gen-plugins/**", "cmd/grasp/**", "kernel/**", "internal/buildmanifest/**",
        "internal/archguard/**", "profiles/**", "plugins/**", "web/src/plugins/**", "web/scripts/**",
    )

    hygiene, race = [], []
    if server:
        hygiene.append({"name": "server", "dir": "."})
        race.extend({"name": name, "dir": "."} for name in ("server-core", "server-handlers", "server-rest"))
    # Gateway changes also exercise the shared link module.
    for name, enabled in (("gateway", gateway), ("link", gateway), ("sandbox", sandbox)):
        if enabled:
            module = {"name": name, "dir": f"sandbox-gateway/{name}"}
            hygiene.append(module)
            race.append(module)

    # Balance the two no-Artifact builds across existing Chromium runners.
    # Gateway-only changes still exercise the original six profiles.
    profiles = [
        {"profile": "full", "browser": True, "bindings": bindings},
        {"profile": "development", "browser": True,
         "extra": "web-without-artifact-with-reference" if image else ""},
        {"profile": "headless"},
        {"profile": "minimal"},
        {"profile": "core-only"},
        {"profile": "without-page-harness", "browser": True,
         "extra": "web-without-artifact" if image else ""},
    ]

    return {
        "go-hygiene": {"include": hygiene} if hygiene else None,
        "go-race": {"include": race} if race else None,
        "logging-contract": server or gateway or changed(
            ".github/scripts/check-logging.py", ".github/scripts/test-check-logging.py",
        ),
        "server-image": image,
        "minimal-feature-build": image,
        "real-backend-e2e": {"include": profiles} if image or gateway else None,
    }


def verify(needs):
    for name, job in needs.items():
        print(f"{name}={job['result']}")
    if any(needs[name]["result"] != "success" for name in ("gate", "changes")):
        raise ValueError("gate and changes must both succeed")
    selected = json.loads(needs["changes"]["outputs"]["plan"])
    if set(selected) != set(needs) - {"gate", "changes"}:
        raise ValueError("planned jobs and ci-required dependencies differ")
    for name, job in selected.items():
        expected = "success" if job else "skipped"
        if needs[name]["result"] != expected:
            raise ValueError(f"{name}: expected {expected}, got {needs[name]['result']}")


if __name__ == "__main__":
    if sys.argv[1:] == ["verify"]:
        try:
            verify(json.loads(os.environ["NEEDS"]))
        except ValueError as error:
            sys.exit(f"::error::{error}")
    elif sys.argv[1:] == ["plan"]:
        paths = changed_paths() if os.environ["GITHUB_EVENT_NAME"] == "pull_request" else set()
        jobs = plan(paths)
        print(json.dumps(jobs, indent=2))
        with open(os.environ["GITHUB_OUTPUT"], "a") as output:
            print("plan=" + json.dumps(jobs, separators=(",", ":")), file=output)
    else:
        sys.exit("usage: ci_plan.py plan|verify")
