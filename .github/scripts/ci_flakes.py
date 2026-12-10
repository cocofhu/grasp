#!/usr/bin/env python3
"""Report suspected flakes when ci-required fails and later passes on the same workflow run."""

import argparse
from datetime import datetime, timedelta, timezone
import json
import os
import re
import urllib.parse
import urllib.request

REQUIRED_JOB = "ci-required"
FAILURES = {"failure", "timed_out"}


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
    """Compare only attempts bound to one run and its immutable commit."""
    current_attempt = run["run_attempt"]
    current = api.jobs(run["id"], current_attempt)
    conclusion = required_conclusion(current)
    if conclusion is None:
        return None, None
    if conclusion != "success" or current_attempt < 2:
        return conclusion, None

    passed_jobs = {job["name"] for job in current if job["conclusion"] == "success"}
    for attempt in range(current_attempt - 1, 0, -1):
        earlier = api.jobs(run["id"], attempt)
        if required_conclusion(earlier) not in FAILURES:
            continue
        changed = sorted({job["name"] for job in earlier
                          if job["conclusion"] in FAILURES and job["name"] in passed_jobs})
        return conclusion, (attempt, current_attempt, changed)
    return conclusion, None


def report(api, runs, heading):
    completed, suspected = set(), {}
    for run in runs:
        result, change = inspect(api, run)
        commit = run["head_sha"]
        if result == "success" or result in FAILURES:
            completed.add(commit)
        if change:
            suspected[commit] = (run, change)
    print(f"## {heading}\n")
    total = len(completed)
    affected = len(suspected)
    if total:
        print(f"{affected}/{total} commits ({100 * affected / total:.1f}%) had a failed required check pass on rerun.\n")
    else:
        print("No completed required checks were available for this window.\n")
    for commit, (run, (failed, passed, jobs)) in sorted(suspected.items(), key=lambda pair: pair[1][0]["id"]):
        names = ", ".join(f"`{job.replace(chr(96), chr(39))}`" for job in jobs)
        print(f"- [{commit[:12]}]({run['html_url']}) · attempt {failed} failed, attempt {passed} passed · {names}")
    if suspected:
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
        if heading:
            report(api, [run], heading)
        return

    cutoff = (datetime.now(timezone.utc) - timedelta(days=args.days)).isoformat(timespec="seconds")
    runs = api.list("/workflows/ci.yml/runs", "workflow_runs", branch="main",
                   event="push", status="completed", created=f">={cutoff}")
    report(api, runs, f"CI on main over the last {args.days} days")


if __name__ == "__main__":
    main()
