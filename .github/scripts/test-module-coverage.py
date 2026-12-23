#!/usr/bin/env python3
"""Offline coverage for per-module coverage floors."""

import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest


SCRIPT = Path(__file__).with_name("module_coverage.py").resolve()
PREFIX = "github.com/cocofhu/grasp/"


class ModuleCoverageTests(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory(prefix="grasp-module-coverage-")
        self.addCleanup(directory.cleanup)
        self.root = Path(directory.name)
        (self.root / "architecture.json").write_text(json.dumps({"modules": {"platform": {"dir": "internal"}}}))
        self.plugin = self.root / "plugins/artifact"
        self.plugin.mkdir(parents=True)
        (self.plugin / "architecture.json").write_text(json.dumps({"modules": {"artifact": {"dir": "."}}}))
        self.profile = self.root / "cover.out"
        self.floors = self.root / "floors.json"

    def write_profile(self, *blocks):
        lines = ["mode: set"]
        lines += [f"{PREFIX}{path}:{line}.1,{line}.9 {statements} {count}"
                  for line, (path, statements, count) in enumerate(blocks, start=1)]
        self.profile.write_text("\n".join(lines) + "\n")

    def run_coverage(self, *args):
        return subprocess.run(
            [sys.executable, SCRIPT, "--profile", self.profile, "--root", self.root, "--floors", self.floors, *args],
            capture_output=True, text=True, check=False, env={"PATH": "/usr/bin:/bin"},
        )

    def test_longest_registered_path_owns_the_package(self):
        self.write_profile(
            ("plugins/artifact/internal/app/a.go", 3, 1),
            ("plugins/artifact/internal/app/a.go", 1, 0),
            ("internal/config/c.go", 4, 0),
        )
        self.floors.write_text(json.dumps({"artifact": 75, "platform": 0}))
        result = self.run_coverage()
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertIn("| artifact | 4 | 75.0% | 75% |", result.stdout)
        self.assertIn("| platform | 4 | 0.0% | 0% |", result.stdout)

    def test_separate_gateway_module_is_outside_server_coverage(self):
        self.write_profile(("link/identity.go", 5, 0), ("internal/config/c.go", 1, 1))
        self.floors.write_text(json.dumps({"platform": 100}))
        self.assertEqual(self.run_coverage().returncode, 0)

    def test_unowned_package_cannot_escape_coverage(self):
        self.write_profile(("plugins/missing/source.go", 1, 1))
        result = self.run_coverage()
        self.assertEqual(result.returncode, 2)
        self.assertIn("unowned Go package", result.stderr)

    def test_exact_package_override_wins(self):
        (self.plugin / "architecture.json").write_text(json.dumps({
            "modules": {"artifact": {"dir": "."}}, "packages": {"routes": "platform"},
        }))
        self.write_profile(("plugins/artifact/routes/a.go", 1, 0), ("plugins/artifact/routes/sub/b.go", 2, 1))
        self.floors.write_text(json.dumps({"artifact": 100, "platform": 0}))
        result = self.run_coverage()
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)

    def test_module_below_its_floor_fails(self):
        self.write_profile(("plugins/artifact/a.go", 10, 0), ("plugins/artifact/a.go", 10, 1))
        self.floors.write_text(json.dumps({"artifact": 60}))
        result = self.run_coverage()
        self.assertEqual(result.returncode, 1)
        self.assertIn("artifact: 50.0% is below its floor of 60%", result.stdout)

    def test_module_without_a_floor_fails_and_stale_floor_fails(self):
        self.write_profile(("plugins/artifact/a.go", 1, 1))
        self.floors.write_text(json.dumps({"removed": 10}))
        result = self.run_coverage()
        self.assertEqual(result.returncode, 1)
        self.assertIn("artifact: 100.0% has no floor", result.stdout)
        self.assertIn("removed: has a floor but no measured statements", result.stdout)

    def test_update_rounds_down_with_one_point_of_headroom(self):
        self.write_profile(("plugins/artifact/a.go", 2, 1), ("plugins/artifact/a.go", 1, 0))
        self.assertEqual(self.run_coverage("--update").returncode, 0)
        self.assertEqual(json.loads(self.floors.read_text()), {"artifact": 65})
        self.assertEqual(self.run_coverage().returncode, 0)

    def test_block_covered_by_any_test_binary_counts_once(self):
        lines = ["mode: set", f"{PREFIX}plugins/artifact/a.go:1.1,1.9 2 0", f"{PREFIX}plugins/artifact/a.go:1.1,1.9 2 1"]
        self.profile.write_text("\n".join(lines) + "\n")
        self.floors.write_text(json.dumps({"artifact": 100}))
        result = self.run_coverage()
        self.assertEqual(result.returncode, 0, result.stdout)
        self.assertIn("| artifact | 2 | 100.0% | 100% |", result.stdout)

    def test_invalid_profile_is_an_error(self):
        self.profile.write_text("not a profile\n")
        result = self.run_coverage()
        self.assertEqual(result.returncode, 2)
        self.assertIn("not a Go cover profile", result.stderr)


if __name__ == "__main__":
    unittest.main()
