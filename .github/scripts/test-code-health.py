#!/usr/bin/env python3
"""Offline coverage of the weekly report against a temporary Git history."""

import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest


SCRIPT = Path(__file__).with_name("code_health.py").resolve()
MANIFEST = "modules.json"
ALLOWLIST = "internal/archguard/allowlist.json"


class CodeHealthTests(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory(prefix="grasp-code-health-")
        self.addCleanup(directory.cleanup)
        self.root = Path(directory.name)
        self.git("init", "-q", "-b", "main")
        self.git("config", "user.name", "Report Fixture")
        self.git("config", "user.email", "report@example.com")
        self.git("config", "commit.gpgsign", "false")
        self.git("config", "core.hooksPath", self.root / "hooks")
        self.modules = {
            "alpha": {"paths": ["internal/services/alpha*.go"]},
            "alpha-tools": {"paths": ["internal/services/alpha_tools*.go"]},
            "beta": {"paths": ["internal/services/beta/exact.go"], "tables": ["BetaRecord"]},
            "common": {"paths": ["internal/services"]},
        }
        self.allowlist = {
            "alpha -> beta": "legacy layer edge",
            "alpha -> BetaRecord": "legacy table access",
            "cycle: alpha, beta": "legacy cycle",
            "internal/services": "6010: legacy package cap",
        }
        self.write("architecture.json", json.dumps({"modules": {
            "common": {"dir": "internal/services"},
            "alpha": {"dir": "internal/services/alpha"},
            "alpha-tools": {"dir": "internal/services/alpha/tools"},
            "beta": {"dir": "internal/services/beta"},
        }}))
        self.write(ALLOWLIST, json.dumps(self.allowlist))
        self.write("old.txt", "Outside the window\n")
        self.commit("2026-07-01", "baseline")

    def test_reads_split_manifests_and_the_older_single_file(self):
        sys.path.insert(0, str(SCRIPT.parent))
        import code_health

        (self.root / "architecture.json").unlink()
        self.write(MANIFEST, json.dumps({"modules": self.modules}))
        self.commit("2026-11-01", "archive of single manifest")
        legacy = self.git("rev-parse", "HEAD")
        (self.root / MANIFEST).unlink()
        self.write("architecture.json", json.dumps({"layers": []}))
        for name, module in self.modules.items():
            self.write(f"modules/{name}.json", json.dumps(module))
        self.commit("2026-12-01", "split the manifest")
        self.assertEqual(code_health.manifest_modules(self.root, legacy), self.modules)
        self.assertEqual(code_health.manifest_modules(self.root, "HEAD"), self.modules)
        self.write("architecture.json", json.dumps({"modules": {"core": {"dir": "internal"}}}))
        self.write("plugins/alpha/architecture.json", json.dumps({"modules": {"alpha": {"dir": "records"}}}))
        self.commit("2026-12-02", "plugin declarations")
        current = code_health.manifest_modules(self.root)
        self.assertEqual(current, code_health.manifest_modules(self.root, "HEAD"))
        self.assertEqual(code_health.owner_of("plugins/alpha/records/api/x.go", current), "alpha")
        self.write("plugins/alpha/architecture.json", json.dumps({
            "assembly": ["alpha"], "modules": {"alpha": {"dir": "records"}},
        }))
        self.commit("2026-12-03", "transitional assembly metadata")
        self.assertEqual(current, code_health.manifest_modules(self.root, "HEAD"))
        with self.assertRaises(ValueError):
            code_health.manifest_modules(self.root)

    def git(self, *args, on_date="2026-12-07"):
        timestamp = f"{on_date}T12:00:00Z"
        return subprocess.check_output(
            ["git", "-C", self.root, *args],
            env={**os.environ, "GIT_AUTHOR_DATE": timestamp, "GIT_COMMITTER_DATE": timestamp},
            stderr=subprocess.PIPE,
        ).decode().strip()

    def write(self, filename, content):
        path = self.root / filename
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(content)

    def commit(self, on_date, title):
        self.git("add", "--all")
        self.git("commit", "-qm", title, on_date=on_date)
        return self.git("rev-parse", "--short=12", "HEAD")

    def run_report(self, *args):
        return subprocess.run(
            [sys.executable, SCRIPT, "--repo", self.root, "--as-of", "2026-12-07", *args],
            capture_output=True, text=True, check=False,
        )

    def test_hotspots_coupling_and_allowlist_trend(self):
        # Nested module roots override broader ones.
        self.write("internal/services/alpha/ordinary.go", "first\nsecond\n")
        self.write("internal/services/beta/exact.go", "one\n")
        self.write("a|b\nname.md", "escaped\n")
        self.write("remove.txt", "deleted later\n")
        self.write("logo.bin", "binary\0data")
        self.commit("2026-10-01", "two modules")

        self.git("checkout", "-qb", "topic")
        self.write("topic.txt", "single change\n")
        self.commit("2026-10-03", "topic branch")
        self.git("checkout", "-q", "main")
        self.write("internal/services/alpha/ordinary.go", "first\nsecond\nthird")
        self.write("internal/services/beta/exact.go", "one\ntwo\n")
        self.write("internal/services/alpha/tools/detail.go", "a tool\n")
        self.write("internal/services/unclaimed.go", "directory fallback\n")
        (self.root / "remove.txt").unlink()
        self.allowlist.pop("cycle: alpha, beta")
        self.allowlist["internal/lifecycle/delete.go#Delete"] = "legacy transaction"
        self.allowlist["internal/example/api"] = "42: initial cap"
        self.allowlist["api: internal/flow -> internal/services"] = "legacy implementation import"
        self.allowlist["connection: internal/flow/run.go"] = "legacy raw connection"
        self.allowlist["app cycle: flow, steps"] = "legacy app cycle"
        self.write(ALLOWLIST, json.dumps(self.allowlist))
        self.commit("2026-11-01", "ratchet and packages")
        merged = self.git("merge", "-q", "--no-ff", "-m", "merge topic", "topic", on_date="2026-11-02")
        self.assertEqual(merged, "")
        tip = self.git("rev-parse", "--short=12", "HEAD")

        result = self.run_report()
        self.assertEqual(result.returncode, 0, result.stderr)
        text = result.stdout
        self.assertIn("| internal/services/alpha/ordinary.go | 2 | 3 | 6 |", text)
        self.assertIn("| internal/services/beta/exact.go | 2 | 2 | 4 |", text)
        self.assertIn("| topic.txt | 1 | 1 | 1 |", text)
        self.assertIn("| a&#124;b\\nname.md | 1 | 1 | 1 |", text)
        for omitted in ("old.txt", "remove.txt", "logo.bin"):
            self.assertNotIn(omitted, text)
        self.assertIn("| alpha | beta | 2 |", text)
        self.assertIn("| alpha-tools | beta | 1 |", text)
        self.assertIn("| beta | common | 1 |", text)
        self.assertIn("| 2026-07-01 |", text)
        self.assertIn("| 1 | 1 | 1 | 0 | 1 | 0 | 0 | 0 | 0 |", text)
        self.assertIn("| 1 | 1 | 1 | 1 | 1 | 1 | 1 | 1 | 0 |", text)
        self.assertNotIn(tip, text)

    def test_reports_duplication_without_a_threshold(self):
        self.write("js.json", json.dumps({"statistics": {"total": {"clones": 2, "duplicatedLines": 21, "percentage": 90}}}))
        self.write("go.txt", "a.go:1,10: b.go:3,13\na.go:6,11: c.go:1,5\n")
        result = self.run_report("--jscpd", self.root / "js.json", "--dupl", self.root / "go.txt")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("**2** clone pairs, **21** duplicate lines (90%)", result.stdout)
        self.assertIn("Go (dupl) **2** reported clone locations.", result.stdout)


if __name__ == "__main__":
    unittest.main()
