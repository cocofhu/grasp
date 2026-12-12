#!/usr/bin/env python3
"""Report failed jobs that pass on rerun in ci or a workflow watched by ci-required."""

import argparse
from datetime import datetime, timedelta, timezone
import json
import os
import re
from typing import NamedTuple
import urllib.parse
import urllib.request

REQUIRED_JOB = "ci-required"
WORKFLOWS = ("ci", "ci-server", "ci-gateway", "ci-sandbox", "ci-web", "ci-docs",
             "ci-agent-e2e", "e2e-restart", "security", "fuzz")
FAILURES = {"failure", "timed_out"}


class Attempt(NamedTuple):
    number: int
    url: str


class Actions:
    def __init__(self, api_url, repository, token):
        if not re.fullmatch(r"[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+", repository):
            raise ValueError("expected a GitHub owner/repository")
        self.base = f"{api_url.rstrip('/')}/repos/{repository}/actions"
        self.headers = {"Accept": "application/vnd.github+json", "User-Agent": "grasp-ci-flakes"}
        if token:
            self.headers["Authorization"] = f"Bearer {token}"

    def read(self, route, **params):
        suffix = "?" + urllib.parse.urlencode(params) if params else ""
        request = urllib.request.Request(self.base + route + suffix, headers=self.headers)
        with urllib.request.urlopen(request, timeout=30) as response:
            return json.load(response)

    def list(self, route, field, **params):
        for page in range(1, 11):
            rows = self.read(route, page=page, per_page=100, **params)[field]
            yield from rows
            if len(rows) < 100:
                return
        raise RuntimeError("GitHub did not return a complete Actions history window")

    def jobs(self, run_id, attempt):
        return list(self.list(f"/runs/{run_id}/attempts/{attempt}/jobs", "jobs"))


def required_conclusion(jobs):
    return next((job["conclusion"] for job in jobs if job["name"] == REQUIRED_JOB), None)


def inspect(api, run):
    """Match jobs within one workflow run, including partial reruns of failed jobs."""
    primary = run["name"] == "ci"
    current_attempt = run["run_attempt"]
    if not primary and (current_attempt == 1 or run["conclusion"] != "success"):
        return None, {}
    current = api.jobs(run["id"], current_attempt)
    conclusion = required_conclusion(current) if primary else None
    if current_attempt == 1 or (primary and conclusion != "success"):
        return conclusion, {}

    failed, recovered = {}, {}
    for attempt in range(1, current_attempt + 1):
        jobs = current if attempt == current_attempt else api.jobs(run["id"], attempt)
        for job in jobs:
            name = job["name"]
            evidence = Attempt(attempt, job.get("html_url") or f"{run['html_url']}/attempts/{attempt}")
            if job["conclusion"] in FAILURES:
                failed[name] = evidence
            elif job["conclusion"] == "success" and name in failed and failed[name].number < attempt:
                recovered[name] = (failed.pop(name), evidence)
    return conclusion, recovered


def related_runs(api, trigger):
    """Include the triggering rerun even before the repository run list catches up."""
    yield trigger
    keys = ("head_sha", "event", "head_branch")
    for run in api.list("/runs", "workflow_runs", head_sha=trigger["head_sha"],
                        event=trigger["event"], status="completed"):
        if run["id"] == trigger["id"] or run["name"] not in WORKFLOWS or run["run_attempt"] == 1:
            continue
        if all(run[key] == trigger[key] for key in keys):
            yield run


def window_runs(api, cutoff):
    # Query each workflow separately to keep the window below the repository-wide
    # search limit. Most siblings have a single attempt and need no job queries.
    for name in WORKFLOWS:
        yield from api.list(f"/workflows/{name}.yml/runs", "workflow_runs", branch="main",
                            event="push", status="completed", created=f">={cutoff}")


def report(api, runs, heading, *, weekly=True):
    completed, gate_reruns, suspected = set(), set(), {}
    for run in runs:
        result, recovered = inspect(api, run)
        commit = run["head_sha"]
        if result == "success" or result in FAILURES:
            completed.add(commit)
            if REQUIRED_JOB in recovered:
                gate_reruns.add(commit)
        if recovered:
            suspected.setdefault(commit, []).append((run, recovered))

    print(f"## {heading}\n")
    if weekly:
        # Preserve the original ci-required denominator, excluding legacy runs.
        total = len(completed)
        if not total:
            print("No completed required checks were available for this window.")
            return
        suspected = {sha: rows for sha, rows in suspected.items() if sha in completed}
        for label, count in [("ci-required", len(gate_reruns)), ("Any tracked job", len(suspected))]:
            print(f"- {label} passed on rerun for {count}/{total} commits ({100 * count / total:.1f}%).")
    if not suspected:
        print("\nNo failed jobs recovered on rerun.")
        return
    for commit, rows in sorted(suspected.items()):
        print(f"\n### `{commit[:12]}`\n")
        for run, jobs in sorted(rows, key=lambda row: row[0]["id"]):
            for job, (failed, passed) in sorted(jobs.items()):
                name = job.replace("`", "'")
                print(f"- {run['name']} · `{name}` · [attempt {failed.number} failed]({failed.url}), "
                      f"[attempt {passed.number} passed]({passed.url})")
    print("\nSuspected flakes require confirmation from the failed job log and unchanged test dependencies.")


def rerun_heading(run):
    event = run.get("event")
    if event == "pull_request":
        return "Pull request CI rerun"
    if event == "push" and run.get("head_branch") == "main":
        return "CI rerun on main"
    return None


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--run-id", type=int)
    parser.add_argument("--days", type=int, default=14)
    args = parser.parse_args()
    if args.days < 1:
        parser.error("--days must be positive")
    api = Actions(os.environ.get("GITHUB_API_URL", "https://api.github.com"),
                  os.environ["GITHUB_REPOSITORY"], os.environ.get("GH_TOKEN", ""))
    if args.run_id:
        run = api.read(f"/runs/{args.run_id}")
        heading = rerun_heading(run)
        if heading and run["name"] in WORKFLOWS:
            report(api, related_runs(api, run), heading, weekly=False)
        return

    cutoff = (datetime.now(timezone.utc) - timedelta(days=args.days)).isoformat(timespec="seconds")
    report(api, window_runs(api, cutoff), f"CI on main over the last {args.days} days")


if __name__ == "__main__":
    main()
