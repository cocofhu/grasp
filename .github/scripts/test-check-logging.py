#!/usr/bin/env python3
"""Test missing, renamed, duplicated and skipped Go tests without a Go build."""

from pathlib import Path
import runpy
import unittest

runner = runpy.run_path(str(Path(__file__).with_name("check-logging.py")))
verify = runner["verify"]


class LoggingTests(unittest.TestCase):
    def test_event_catalog(self):
        for invalid in ({}, {"new": []}, {"new": ["other:Test.*"]}):
            with self.assertRaises(ValueError):
                runner["contracts"](invalid)
        jobs = runner["contracts"]({"new": ["plugins/new:TestRun", "plugins/new:TestRun"]})
        self.assertEqual(jobs["."]["plugins/new"], ["TestRun"])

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
