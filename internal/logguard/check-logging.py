#!/usr/bin/env python3
"""Require every named logging contract to run once and pass in its own Go package."""

import argparse
from collections import defaultdict
import json
from pathlib import Path
import re
import subprocess
import sys

ROOT = Path(__file__).resolve().parents[2]


def contracts(catalog, gateway_only=False):
    # Cross-cutting tests are required independently of individual event owners.
    jobs = {
        ".": {
            "internal/logguard": ["TestBusinessLogPolicy", "TestRejectUnsafeLogs"],
            "cmd/grasp": ["TestServerStartupLog"],
            "cmd/grasp/config": ["TestLoadFailureReason"],
            "cmd/grasp/logging": ["TestServerErrorRedaction", "TestSetupJSON"],
            "kernel/errors": ["TestDiagnosticReference"],
            "plugins/agent/codexlogin/internal/app": ["TestCodexLoginFailureLogs"],
            "plugins/sandbox/gateway": ["TestGatewayControlRequestID"],
        },
        "sandbox-gateway/link": {"": ["TestStreamCorrelation"]},
        "sandbox-gateway/gateway": {
            "cmd/server": ["TestGatewayStartupLog"],
            "internal/logging": ["TestGatewayErrorRedaction", "TestInitJSONFields"],
        },
    }
    if not catalog:
        raise ValueError("empty business event catalog")
    for event, targets in catalog.items():
        if not isinstance(targets, list) or not targets:
            raise ValueError(f"{event} has no contract tests")
        for target in targets:
            if not re.fullmatch(r"[a-zA-Z0-9_/-]+:Test[A-Z0-9][A-Za-z0-9_]*", target):
                raise ValueError(f"invalid test for {event}: {target}")
            path, test = target.split(":")
            if test in {"TestServerLoggingContracts", "TestGatewayLoggingContracts"}:
                raise ValueError(f"recursive contract: {target}")
            module = next((m for m in jobs if path == m or path.startswith(m + "/")), ".")
            package = path[len(module):].lstrip("/") if module != "." else path
            tests = jobs[module].setdefault(package, [])
            if test not in tests:
                tests.append(test)
    if gateway_only:
        # A Gateway-only PR runs no Server matrix entries. Keep the shared
        # static audit without pulling the Server application into this job.
        jobs["."] = {"internal/logguard": jobs["."]["internal/logguard"]}
    return jobs


def verify(expected, events):
    seen = defaultdict(list)
    failures = []
    for event in events:
        name = event.get("Test", "")
        key = (event.get("Package"), name.split("/")[0])
        action = event["Action"]
        if key in expected:
            if action in {"skip", "fail"}:
                failures.append(f"{key[0]}.{name} reported {action}")
            if "/" not in name and action in {"run", "pass"}:
                seen[key].append(action)
    for key in sorted(expected):
        if seen[key] != ["run", "pass"]:
            failures.append(f"{key[0]}.{key[1]} must run once and pass, got {seen[key]}")
    return failures


def run(directory, packages, race):
    cwd = ROOT / directory
    module = subprocess.check_output(["go", "list", "-m"], cwd=cwd, text=True).strip()
    expected = {(f"{module}/{p}".rstrip("/"), test) for p, tests in packages.items() for test in tests}
    pattern = "^(" + "|".join(sorted({test for _, test in expected})) + ")$"
    cmd = ["go", "test", "-count=1", "-json"]
    if race:
        cmd.append("-race")
    cmd.extend(["-run", pattern, *["./" + p for p in packages]])
    result = subprocess.run(cmd, cwd=cwd, text=True, stdout=subprocess.PIPE)
    events = [json.loads(line) for line in result.stdout.splitlines()]
    failures = verify(expected, events)
    if result.returncode or failures:
        for event in events:
            if "Output" in event:
                print(event["Output"], end="")
        for message in failures:
            print(f"::error::{message}")
        return False
    print(f"{module} passed all {len(expected)} logging contracts", flush=True)
    return True


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--gateway-only", action="store_true")
    parser.add_argument("--race", action="store_true")
    args = parser.parse_args()
    catalog = json.loads((ROOT / "internal/logguard/testdata/events.json").read_text())
    jobs = contracts(catalog, args.gateway_only)
    results = [run(directory, packages, args.race) for directory, packages in jobs.items()]
    sys.exit(0 if all(results) else 1)
