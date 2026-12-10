#!/usr/bin/env python3
"""Offline coverage for architecture metrics and the archguard report format."""

import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest


SCRIPT = Path(__file__).with_name("arch_metrics.py").resolve()
HEADER = "| Archguard check | Allowlist entries |\n| --- | ---: |\n"
BASE_COUNTS = "| layers | 29 |\n| cycles | 1 |\n| tables | 126 |\n| package lines | 6 |\n"


class ArchitectureMetricsTests(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory(prefix="grasp-arch-metrics-")
        self.addCleanup(directory.cleanup)
        root = Path(directory.name)
        self.repo = root / "repo"
        self.repo.mkdir()
        self.archguard_report = root / "report.md"
        self.archguard_report.write_text(HEADER + BASE_COUNTS)
        self.git("init", "-q", "-b", "main")
        self.git("config", "user.name", "Metrics Fixture")
        self.git("config", "user.email", "metrics@example.com")
        self.git("config", "commit.gpgsign", "false")
        self.git("config", "core.hooksPath", root / "hooks")

    def git(self, *args, day="2026-12-07"):
        stamp = f"{day}T12:00:00Z"
        return subprocess.check_output(
            ["git", "-C", self.repo, *args],
            env={**os.environ, "GIT_AUTHOR_DATE": stamp, "GIT_COMMITTER_DATE": stamp},
            stderr=subprocess.PIPE,
            text=True,
        ).strip()

    def write(self, filename, contents):
        path = self.repo / filename
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(contents)

    def commit(self, day, message):
        self.git("add", "--all")
        self.git("commit", "--allow-empty", "-qm", message, day=day)
        return self.git("rev-parse", "HEAD")

    def run_report(self, *args):
        return subprocess.run(
            [sys.executable, SCRIPT, "--repo", self.repo, *args],
            capture_output=True,
            env={**os.environ, "ARCHGUARD_REPORT": str(self.archguard_report)},
            text=True,
            check=False,
        )

    def test_scope_medians_and_source_sizes_use_the_selected_commit(self):
        go_sources = {
            "server/internal/services/legacy.go": "package services\n\n// one\n// two\n// three\n// four\n",
            "server/internal/services/keep.go": "package services\n\n// last line",
            "server/internal/services/keep_test.go": "package services\n" + "\n" * 20,
            "server/internal/platform/platform.go": "package platform\n" + "\n" * 3,
            "server/internal/query/query.go": "package query\n\n",
            "server/internal/tiny/tiny.go": "package tiny\n",
            "server/cmd/demo/main.go": "package main\n" + "\n" * 4,
            "server/pkg/obsolete/obsolete.go": "package obsolete\n" + "\n" * 12,
            "server/internal/example/testdata/fixture.go": "package fixture\n" + "\n" * 30,
        }
        for filename, contents in go_sources.items():
            self.write(filename, contents)
        self.write("web/src/legacy/drop.ts", "export const gone = true\n")
        self.commit("2026-07-01", "outside the reporting window")

        (self.repo / "server/internal/newowner").mkdir()
        self.git("mv", "server/internal/services/legacy.go", "server/internal/newowner/moved.go")
        self.git("rm", "server/pkg/obsolete/obsolete.go")
        self.write("web/src/panels/viewer.ts", "export const newer = true\n")
        self.commit("2026-10-01", "rename, delete and add")

        self.write("server/settings.json", "{}\n")
        self.commit("2026-10-02", "server config only")

        self.git("checkout", "-qb", "topic")
        self.write("web/package.json", "{}\n")
        self.write("web/src/panels/window state.ts", "export const x = 1\n")
        self.write("web/src/panels/line\nbreak.ts", "export const y = 2\n")
        self.git("rm", "web/src/legacy/drop.ts")
        self.commit("2026-10-03", "web changes")

        self.git("checkout", "-q", "main")
        self.write("docs/guide.md", "guide\n")
        self.commit("2026-10-04", "docs only")
        self.commit("2026-10-05", "empty commit")
        self.git("merge", "--no-ff", "-qm", "merge topic", "topic", day="2026-12-07")
        selected = self.git("rev-parse", "HEAD")
        self.write("server/internal/services/keep.go", "package services\n" + "\n" * 50)
        self.commit("2026-12-08", "newer commit")
        self.write("server/internal/services/untracked.go", "package services\n" + "\n" * 70)

        result = self.run_report("--ref", selected, "--archguard-report", self.archguard_report)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn(f"Commit `{selected}`", result.stdout)
        self.assertIn("contains 5 non-merge commits", result.stdout)
        self.assertIn("| server + web | 3 | 3 | 3 |", result.stdout)
        self.assertIn("| server | 2 | 1.5 | 1.5 |", result.stdout)
        self.assertIn("| web | 2 | 2 | 2.5 |", result.stdout)
        self.assertIn("`server/internal/services` has **3** non-test Go lines.", result.stdout)
        self.assertLess(result.stdout.index("| server/internal/newowner | 6 |"),
                        result.stdout.index("| server/cmd/demo | 5 |"))
        self.assertIn("| server/internal/platform | 4 |", result.stdout)
        self.assertIn("| server/internal/query | 2 |", result.stdout)
        for omitted in ("server/internal/tiny", "server/internal/example/testdata", "server/pkg/obsolete"):
            self.assertNotIn(omitted, result.stdout)

    def test_cross_scope_rename_counts_once_in_the_combined_scope(self):
        self.write("server/internal/files/old.go", "package files\n")
        self.commit("2026-07-01", "old file")
        (self.repo / "web/src").mkdir(parents=True)
        self.git("mv", "server/internal/files/old.go", "web/src/new.go")
        self.commit("2026-12-07", "move across scopes")

        result = self.run_report()
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("| server + web | 1 | 2 | 1 |", result.stdout)
        self.assertIn("| server | 1 | 1 | 1 |", result.stdout)
        self.assertIn("| web | 1 | 1 | 1 |", result.stdout)

    def test_empty_scope_has_no_numeric_median(self):
        self.commit("2026-12-07", "empty commit")
        result = self.run_report()
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("contains 1 non-merge commits", result.stdout)
        self.assertIn("| server + web | 0 | n/a | n/a |", result.stdout)
        self.assertIn("| server | 0 | n/a | n/a |", result.stdout)
        self.assertIn("| web | 0 | n/a | n/a |", result.stdout)
        self.assertIn("`server/internal/services` has **0** non-test Go lines.", result.stdout)

    def test_latest_archguard_table_can_include_new_checks(self):
        self.commit("2026-12-07", "empty commit")
        self.archguard_report.write_text(
            "## Previous run\n\n"
            + HEADER
            + BASE_COUNTS.replace("29", "98")
            + "\n## Current run\n\n"
            + HEADER
            + BASE_COUNTS
            + "| transactions | 3 |\n| API exports | 0 |\n| extension providers | 2 |\n"
        )
        result = self.run_report()
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertNotIn("| layers | 98 |", result.stdout)
        for check in ("| layers | 29 |", "| transactions | 3 |", "| API exports | 0 |", "| extension providers | 2 |"):
            self.assertIn(check, result.stdout)

    def test_malformed_or_incomplete_archguard_table_is_rejected(self):
        self.commit("2026-12-07", "empty commit")
        invalid = (
            ("wrong header", BASE_COUNTS, "missing Archguard allowlist table"),
            ("bad separator", HEADER.replace("---:", "--:") + BASE_COUNTS, "invalid Archguard table separator"),
            ("negative count", HEADER + BASE_COUNTS.replace("29", "-1"), "invalid Archguard count row"),
            ("duplicate check", HEADER + BASE_COUNTS + "| cycles | 1 |\n", "duplicate Archguard check"),
            ("truncated", HEADER + "| layers | 29 |\n", "missing Archguard checks"),
            ("bad later table", HEADER + BASE_COUNTS + "\n" + HEADER, "missing Archguard checks"),
        )
        for name, contents, message in invalid:
            with self.subTest(name=name):
                self.archguard_report.write_text(contents)
                result = self.run_report()
                self.assertEqual(result.returncode, 1, result.stderr)
                self.assertIn(message, result.stderr)
                self.assertEqual(result.stdout, "")


if __name__ == "__main__":
    unittest.main()
