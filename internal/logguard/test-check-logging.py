#!/usr/bin/env python3
"""Test missing, renamed, duplicated and skipped Go tests without a Go build."""

from pathlib import Path
import runpy
import unittest

runner = runpy.run_path(str(Path(__file__).with_name("check-logging.py")))
verify = runner["verify"]


class LoggingTests(unittest.TestCase):
    def test_event_catalog(self):
        for invalid in ({}, {"new": []}, {"new": ["other:Test.*"]},
                        {"new": ["internal/logguard:TestServerLoggingContracts"]},
                        {"new": ["sandbox-gateway/gateway/internal/logguard:TestGatewayLoggingContracts"]}):
            with self.assertRaises(ValueError):
                runner["contracts"](invalid)
        jobs = runner["contracts"]({"new": ["plugins/new:TestRun", "plugins/new:TestRun"]})
        self.assertEqual(jobs["."]["plugins/new"], ["TestRun"])

    def test_gateway_includes_static_audit_and_link(self):
        catalog = {"new": ["plugins/new:TestServer", "sandbox-gateway/gateway/internal/api:TestGateway"]}
        jobs = runner["contracts"](catalog, gateway_only=True)
        self.assertEqual(list(jobs["."]), ["internal/logguard"])
        self.assertIn("TestBusinessLogPolicy", jobs["."]["internal/logguard"])
        self.assertIn("TestStreamCorrelation", jobs["sandbox-gateway/link"][""])
        self.assertIn("TestGateway", jobs["sandbox-gateway/gateway"]["internal/api"])

    def test_required_job_selection(self):
        plan = runpy.run_path(str(runner["ROOT"] / ".github/scripts/ci_plan.py"))["plan"]
        for path, group in (("cmd/grasp/main.go", "server-rest"), ("kernel/errors/error.go", "server-rest"),
                            ("plugins/new/service.go", "server-rest"), ("internal/logguard/check-logging.py", "server-rest"),
                            ("sandbox-gateway/gateway/internal/api/router.go", "gateway"),
                            ("sandbox-gateway/link/request_id.go", "gateway")):
            with self.subTest(path=path):
                jobs = plan({path})["go-race"]["include"]
                self.assertIn(group, [job["name"] for job in jobs])

    def test_requires_positive_evidence(self):
        def events(*actions):
            return [{"Package": "app", "Test": "TestLog", "Action": a} for a in actions]

        expected = {("app", "TestLog")}
        self.assertFalse(verify(expected, events("run", "output", "pass")))
        for case in ([], events("run", "skip"), events("run", "fail"), events("pass"),
                     events("run", "pass") * 2,
                     [{**e, "Package": "other"} for e in events("run", "pass")],
                     [{**e, "Test": "TestLogRenamed"} for e in events("run", "pass")],
                     events("run", "pass") + [{"Package": "app", "Test": "TestLog/branch", "Action": "skip"}]):
            with self.subTest(case=case):
                self.assertTrue(verify(expected, case))


if __name__ == "__main__":
    unittest.main()
