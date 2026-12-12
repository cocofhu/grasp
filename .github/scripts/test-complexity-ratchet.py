#!/usr/bin/env python3
"""Offline coverage for the gocognit / funlen ratchet."""

import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest


SCRIPT = Path(__file__).with_name("complexity_ratchet.py").resolve()


def cognitive(path, function, value, line=10):
    return {"FromLinter": "gocognit", "Pos": {"Filename": path, "Line": line},
            "Text": f"cognitive complexity {value} of func `{function}` is high (> 30)"}


def too_long(path, function, value, line=10):
    return {"FromLinter": "funlen", "Pos": {"Filename": path, "Line": line},
            "Text": f"Function '{function}' is too long ({value} > 150)"}


def statements(path, function, value, line=10):
    return {"FromLinter": "funlen", "Pos": {"Filename": path, "Line": line},
            "Text": f"Function '{function}' has too many statements ({value} > 80)"}


class ComplexityRatchetTests(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory(prefix="grasp-complexity-")
        self.addCleanup(directory.cleanup)
        self.root = Path(directory.name)
        self.repo = self.root / "repo"
        self.repo.mkdir()
        self.git("init", "-q", "-b", "main")
        self.git("config", "user.name", "Ratchet Fixture")
        self.git("config", "user.email", "ratchet@example.com")
        self.git("config", "commit.gpgsign", "false")
        self.git("config", "core.hooksPath", str(self.root / "hooks"))

    def git(self, *args):
        return subprocess.check_output(["git", "-C", self.repo, *args], text=True, stderr=subprocess.PIPE).strip()

    def commit(self, files, message):
        for name, contents in files.items():
            path = self.repo / name
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_text(contents)
        self.git("add", "--all")
        self.git("commit", "-qm", message)
        return self.git("rev-parse", "HEAD")

    def move(self, source, target):
        (self.repo / target).parent.mkdir(parents=True, exist_ok=True)
        self.git("mv", source, target)
        self.git("commit", "-qm", "move")
        return self.git("rev-parse", "HEAD")

    def run_ratchet(self, base, head, base_issues, head_issues, *args):
        reports = {}
        for name, issues in (("base", base_issues), ("head", head_issues)):
            reports[name] = self.root / f"{name}.json"
            reports[name].write_text(json.dumps({"Issues": issues}))
        return subprocess.run(
            [sys.executable, SCRIPT, "--repo", self.repo, "--base", base, "--head", head,
             "--base-report", reports["base"], "--head-report", reports["head"], *args],
            capture_output=True, text=True, check=False, env=os.environ,
        )

    def test_unchanged_and_improved_findings_pass(self):
        base = self.commit({"server/a.go": "package a\n" * 40}, "base")
        result = self.run_ratchet(
            base, base,
            [cognitive("server/a.go", "Big", 40), too_long("server/a.go", "Long", 200)],
            [cognitive("server/a.go", "Big", 35), too_long("server/a.go", "Long", 200)],
        )
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertIn("0 new or worse", result.stdout)

    def test_new_finding_fails(self):
        base = self.commit({"server/a.go": "package a\n"}, "base")
        result = self.run_ratchet(base, base, [], [cognitive("server/a.go", "Fresh", 31)])
        self.assertEqual(result.returncode, 1)
        self.assertIn("server/a.go:10: gocognit/cognitive Fresh = 31 (new)", result.stdout)

    def test_new_gci_finding_fails(self):
        base = self.commit({"server/a.go": "package a\n"}, "base")
        issue = {"FromLinter": "gci", "Pos": {"Filename": "server/a.go", "Line": 1},
                 "Text": "File is not properly formatted (gci)"}
        head = self.commit({"server/a.go": "package a\n\nconst Added = 1\n"}, "head")
        result = self.run_ratchet(base, head, [], [issue])
        self.assertEqual(result.returncode, 1, result.stderr)
        self.assertIn("new finding", result.stdout)

    def test_existing_gci_and_new_advice_are_allowed(self):
        base = self.commit({"server/old.go": "package a\n" * 20}, "base")
        head = self.move("server/old.go", "server/new.go")
        old_gci = {"FromLinter": "gci", "Pos": {"Filename": "server/old.go", "Line": 1},
                   "Text": "File is not properly formatted (gci)"}
        new_gci = {**old_gci, "Pos": {"Filename": "server/new.go", "Line": 2}}
        advice = {"FromLinter": "modernize", "Pos": {"Filename": "server/new.go", "Line": 12},
                  "Text": "modernize this call"}
        result = self.run_ratchet(base, head, [old_gci], [new_gci, advice])
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertIn("modernize this call (report only)", result.stdout)
        self.assertNotIn("properly formatted", result.stdout)

    def test_absolute_paths_match_across_worktrees(self):
        base = self.commit({"server/a.go": "package a\n"}, "base")
        base_tree, head_tree = self.root / "base", self.repo
        issue = {"FromLinter": "gci", "Text": "File is not properly formatted"}
        base_issue = {**issue, "Pos": {"Filename": str(base_tree / "server/a.go"), "Line": 1}}
        head_issue = {**issue, "Pos": {"Filename": str(head_tree / "server/a.go"), "Line": 1}}
        head = self.commit({"server/a.go": "package a\n\nconst Added = 1\n"}, "head")
        result = self.run_ratchet(base, head, [base_issue], [head_issue],
                                  "--base-tree", base_tree, "--head-tree", head_tree)
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)

    def test_body_growth_with_untouched_declaration_fails(self):
        base = self.commit({"server/a.go": "package a\n"}, "base")
        result = self.run_ratchet(
            base, base, [cognitive("server/a.go", "Grown", 31)], [cognitive("server/a.go", "Grown", 45)],
        )
        self.assertEqual(result.returncode, 1)
        self.assertIn("Grown = 45 (was 31)", result.stdout)

    def test_each_rule_is_compared_separately(self):
        base = self.commit({"server/a.go": "package a\n"}, "base")
        result = self.run_ratchet(
            base, base, [too_long("server/a.go", "F", 200)], [statements("server/a.go", "F", 90)],
        )
        self.assertEqual(result.returncode, 1)
        self.assertIn("funlen/statements F = 90 (new)", result.stdout)

    def test_renamed_file_keeps_its_baseline(self):
        base = self.commit({"server/old/a.go": "package a\n" * 40}, "base")
        head = self.move("server/old/a.go", "server/new/a.go")
        result = self.run_ratchet(
            base, head, [cognitive("server/old/a.go", "Moved", 50)], [cognitive("server/new/a.go", "Moved", 50)],
        )
        self.assertEqual(result.returncode, 0, result.stdout)

    def test_function_moved_to_another_file_keeps_its_baseline_once(self):
        base = self.commit({"server/a.go": "package a\n"}, "base")
        result = self.run_ratchet(
            base, base,
            [cognitive("server/services/big.go", "(*Service).Save", 40)],
            [cognitive("server/artifact/app.go", "(*Service).Save", 40),
             cognitive("server/project/app.go", "(*Service).Save", 33)],
        )
        self.assertEqual(result.returncode, 1)
        self.assertIn("server/project/app.go:10: gocognit/cognitive (*Service).Save = 33 (new)", result.stdout)

    def test_same_file_match_wins_over_a_name_elsewhere(self):
        base = self.commit({"server/a.go": "package a\n"}, "base")
        result = self.run_ratchet(
            base, base,
            [cognitive("server/a.go", "Run", 31), cognitive("server/b.go", "Run", 90)],
            [cognitive("server/a.go", "Run", 60), cognitive("server/b.go", "Run", 90)],
        )
        self.assertEqual(result.returncode, 1)
        self.assertIn("server/a.go:10: gocognit/cognitive Run = 60 (was 31)", result.stdout)

    def test_unknown_finding_text_is_an_error(self):
        base = self.commit({"server/a.go": "package a\n"}, "base")
        result = self.run_ratchet(
            base, base, [], [{"FromLinter": "gocognit", "Pos": {"Filename": "server/a.go"}, "Text": "changed format"}],
        )
        self.assertEqual(result.returncode, 2)
        self.assertIn("unrecognized gocognit finding", result.stderr)


if __name__ == "__main__":
    unittest.main()
