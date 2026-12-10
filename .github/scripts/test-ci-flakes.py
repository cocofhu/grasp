#!/usr/bin/env python3
"""Offline coverage for CI attempt classification and report aggregation."""

from contextlib import redirect_stdout
from io import StringIO
import unittest

from ci_flakes import inspect, report, rerun_heading


def job(name, conclusion):
    return {"name": name, "conclusion": conclusion}


def run(id=1, attempt=2, sha="e"*40):
    return {"id": id, "run_attempt": attempt, "head_sha": sha, "html_url": f"https://github.com/example/project/actions/runs/{id}"}


class FakeActions:
    def __init__(self, reports):
        self.reports = reports

    def jobs(self, run_id, attempt):
        return self.reports[run_id, attempt]


class CheckAttempts(unittest.TestCase):
    def test_a_failure_then_success_is_suspected(self):
        actions = FakeActions({
            (1, 1): [job("ci-required", "failure"), job("web-e2e", "failure")],
            (1, 2): [job("ci-required", "success"), job("web-e2e", "success")],
        })
        self.assertEqual(inspect(actions, run()), ("success", (1, 2, ["ci-required", "web-e2e"])))

    def test_previous_cancelled_attempt_is_not_a_failed_test(self):
        actions = FakeActions({
            (1, 1): [job("ci-required", "cancelled")],
            (1, 2): [job("ci-required", "success")],
        })
        self.assertEqual(inspect(actions, run()), ("success", None))

    def test_failed_run_and_run_without_required_check_are_distinguished(self):
        actions = FakeActions({(1, 2): [job("ci-required", "failure")], (2, 1): [job("gate", "success")]})
        self.assertEqual(inspect(actions, run()), ("failure", None))
        self.assertEqual(inspect(actions, run(id=2, attempt=1)), (None, None))

    def test_pull_request_and_main_reruns_are_reported(self):
        self.assertEqual(rerun_heading({"event": "pull_request", "head_branch": "topic"}), "Pull request CI rerun")
        self.assertEqual(rerun_heading({"event": "push", "head_branch": "main"}), "CI rerun on main")
        self.assertIsNone(rerun_heading({"event": "push", "head_branch": "topic"}))

    def test_same_commit_counts_once_and_old_gate_is_skipped(self):
        actions = FakeActions({
            (1, 1): [job("ci-required", "failure")],
            (1, 2): [job("ci-required", "success")],
            (2, 1): [job("ci-required", "success")],
            (3, 1): [job("gate", "success")],
            (4, 1): [job("ci-required", "success")],
        })
        runs = [run(), run(id=2, attempt=1), run(id=3, attempt=1, sha="d"*40), run(id=4, attempt=1, sha="b"*40)]
        stdout = StringIO()
        with redirect_stdout(stdout):
            report(actions, runs, "Two weeks")
        self.assertIn("1/2 commits (50.0%)", stdout.getvalue())
        self.assertIn("/actions/runs/1", stdout.getvalue())
        self.assertNotIn("/actions/runs/3", stdout.getvalue())


if __name__ == "__main__":
    unittest.main()
