#!/usr/bin/env python3
"""Offline coverage for CI attempt classification and report aggregation."""

from contextlib import redirect_stdout
from io import StringIO
from pathlib import Path
import re
import unittest

import ci_flakes
from ci_flakes import inspect, report, rerun_heading


def job(name, conclusion):
    return {"name": name, "conclusion": conclusion}


def run(id=1, attempt=2, sha="e"*40, name="ci", **overrides):
    return {"id": id, "run_attempt": attempt, "head_sha": sha, "name": name,
            "event": "push", "head_branch": "main", "conclusion": "success",
            "html_url": f"https://github.com/example/project/actions/runs/{id}", **overrides}


class FakeActions:
    def __init__(self, reports):
        self.reports = reports

    def jobs(self, run_id, attempt):
        return self.reports[run_id, attempt]


class CheckAttempts(unittest.TestCase):
    def test_a_failure_then_success_is_suspected(self):
        actions = FakeActions({
            (1, 1): [job("ci-required", "failure"), job("gate", "failure")],
            (1, 2): [job("ci-required", "success"), job("gate", "success")],
        })
        result, recovered = inspect(actions, run())
        self.assertEqual(result, "success")
        self.assertEqual(set(recovered), {"ci-required", "gate"})
        for failed, passed in recovered.values():
            self.assertEqual((failed.number, passed.number), (1, 2))

    def test_previous_cancelled_attempt_is_not_a_failed_test(self):
        actions = FakeActions({
            (1, 1): [job("ci-required", "cancelled")],
            (1, 2): [job("ci-required", "success")],
        })
        self.assertEqual(inspect(actions, run()), ("success", {}))

    def test_failed_run_and_run_without_required_check_are_distinguished(self):
        actions = FakeActions({(1, 2): [job("ci-required", "failure")], (2, 1): [job("gate", "success")]})
        self.assertEqual(inspect(actions, run()), ("failure", {}))
        self.assertEqual(inspect(actions, run(id=2, attempt=1)), (None, {}))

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

    def test_sibling_recovers_before_ci_required_finishes_once(self):
        api = FakeActions({
            (1, 1): [job("ci-required", "success")],
            (2, 1): [job("web-e2e", "failure"), job("web", "success")],
            (2, 2): [job("web-e2e", "success")],
        })
        out = StringIO()
        with redirect_stdout(out):
            report(api, [run(attempt=1), run(2, name="ci-web")], "Two weeks")
        self.assertIn("ci-required passed on rerun for 0/1 commits (0.0%)", out.getvalue())
        self.assertIn("Any tracked job passed on rerun for 1/1 commits (100.0%)", out.getvalue())
        self.assertIn("web-e2e", out.getvalue())
        self.assertIn("/actions/runs/2/attempts/1", out.getvalue())

    def test_multiple_workflows_and_partial_reruns_count_one_commit(self):
        api = FakeActions({
            (1, 1): [job("ci-required", "failure")],
            (1, 2): [job("ci-required", "success")],
            (2, 1): [job("web", "failure"), job("web-e2e", "failure")],
            (2, 2): [job("web", "success"), job("web-e2e", "timed_out")],
            (2, 3): [job("web-e2e", "success")],
            (3, 1): [job("server", "failure")],
            (3, 2): [job("server", "success")],
            (4, 1): [job("ci-required", "success")],
        })
        out = StringIO()
        with redirect_stdout(out):
            report(api, [run(), run(2, 3, name="ci-web"), run(3, name="ci-server"),
                         run(4, 1, sha="f"*40)], "Two weeks")
        self.assertEqual(out.getvalue().count("1/2 commits (50.0%)"), 2)
        for name in ("ci-required", "web", "web-e2e", "server"):
            self.assertIn(f"`{name}`", out.getvalue())
        self.assertIn("/actions/runs/2/attempts/2", out.getvalue())

    def test_immediate_sibling_report_needs_no_completed_parent(self):
        api = FakeActions({
            (2, 1): [dict(job("web-e2e", "failure"), html_url="https://example.org/job/1")],
            (2, 2): [dict(job("web-e2e", "success"), html_url="https://example.org/job/2")],
        })
        trigger = run(2, name="ci-web", event="pull_request", head_branch="topic")

        def listing(route, field, **params):
            self.assertEqual((route, field), ("/runs", "workflow_runs"))
            self.assertEqual(params, {"event": "pull_request", "head_sha": trigger["head_sha"],
                                      "status": "completed"})
            return [trigger, dict(trigger, id=3, name="unrelated"),
                    dict(trigger, id=4, head_branch="other"), dict(trigger, id=5, event="push"),
                    dict(trigger, id=6, head_sha="b"*40)]

        api.list = listing
        out = StringIO()
        with redirect_stdout(out):
            report(api, ci_flakes.related_runs(api, trigger), "PR", weekly=False)
        self.assertEqual(out.getvalue().count("`web-e2e`"), 1)
        self.assertIn("[attempt 1 failed](https://example.org/job/1)", out.getvalue())
        self.assertIn("[attempt 2 passed](https://example.org/job/2)", out.getvalue())
        self.assertNotIn("0/0", out.getvalue())

    def test_parent_rerun_includes_completed_sibling_for_the_same_commit(self):
        api = FakeActions({
            (1, 1): [job("ci-required", "failure")],
            (1, 2): [job("ci-required", "success")],
            (2, 1): [job("web-e2e", "failure")],
            (2, 2): [job("web-e2e", "success")],
        })
        api.list = lambda *args, **kwargs: [run(), run(2, name="ci-web")]
        out = StringIO()
        with redirect_stdout(out):
            report(api, ci_flakes.related_runs(api, run()), "CI", weekly=False)
        self.assertIn("ci-web · `web-e2e`", out.getvalue())
        self.assertIn("ci · `ci-required`", out.getvalue())
        self.assertEqual(out.getvalue().count("### "), 1)

    def test_sibling_cancellation_skips_and_different_jobs_do_not_recover(self):
        api = FakeActions({
            (1, 1): [job("web", "failure"), job("web-e2e", "cancelled")],
            (1, 2): [job("web", "skipped"), job("web-e2e", "success")],
        })
        self.assertEqual(inspect(api, run(name="ci-web")), (None, {}))
        # Single attempts and unsuccessful sibling runs do not need job history.
        self.assertEqual(inspect(api, run(2, 1, name="ci-server")), (None, {}))
        self.assertEqual(inspect(api, run(3, name="ci-server", conclusion="failure")), (None, {}))

    def test_weekly_and_event_sources_match_the_gate(self):
        workflows = Path(__file__).resolve().parents[1] / "workflows"
        ci = (workflows / "ci.yml").read_text()
        expected = {"ci", *re.search(r"WORKFLOWS: (\S+)", ci).group(1).split(",")}
        workflow = (workflows / "ci-flake-report.yml").read_text()
        triggers = re.search(r"workflows: \[([^\]]+)\]", workflow).group(1)
        self.assertEqual(set(map(str.strip, triggers.split(","))), expected)
        routes = []

        def listing(route, field, **params):
            routes.append(route)
            self.assertEqual(field, "workflow_runs")
            self.assertEqual(params, {"event": "push", "branch": "main", "status": "completed",
                                      "created": ">=start"})
            return []

        api = FakeActions({})
        api.list = listing
        self.assertEqual(list(ci_flakes.window_runs(api, "start")), [])
        self.assertCountEqual(routes, [f"/workflows/{name}.yml/runs" for name in expected])


if __name__ == "__main__":
    unittest.main()
