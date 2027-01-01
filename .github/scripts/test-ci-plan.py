#!/usr/bin/env python3
"""Offline job selection and ci-required regressions."""

from contextlib import redirect_stdout
from io import StringIO
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

import ci_plan


class PlanTests(unittest.TestCase):
    def check_go(self, jobs, hygiene, race):
        for job, names in (("go-hygiene", hygiene), ("go-race", race)):
            if not names:
                self.assertIsNone(jobs[job])
                continue
            entries = jobs[job]["include"]
            self.assertCountEqual([entry["name"] for entry in entries], names)
            for entry in entries:
                name = entry["name"]
                directory = "." if name.startswith("server") else f"sandbox-gateway/{name}"
                self.assertEqual(entry["dir"], directory)

    def test_empty_diff_and_routing_changes_run_everything(self):
        full = ci_plan.plan(set())
        for path in (".github/workflows/ci.yml", ".github/scripts/ci_plan.py"):
            self.assertEqual(ci_plan.plan({path}), full)
        self.check_go(full, ["server", "gateway", "link", "sandbox"],
                      ["server-core", "server-handlers", "server-rest", "gateway", "link", "sandbox"])
        self.assertTrue(all(full.values()))

    def test_go_modules_and_shared_link(self):
        for path in ("plugins/agent/a.go", "go.sum", "web/src/data/sub/a.ts", "docs/reference/CONFIGURATION.md"):
            with self.subTest(path=path):
                self.check_go(ci_plan.plan({path}), ["server"], ["server-core", "server-handlers", "server-rest"])
        self.check_go(ci_plan.plan({"sandbox-gateway/sandbox/a.go"}), ["sandbox"], ["sandbox"])
        self.check_go(ci_plan.plan({"sandbox-gateway/link/go.mod"}), ["server", "gateway", "link", "sandbox"],
                      ["server-core", "server-handlers", "server-rest", "gateway", "link", "sandbox"])

    def test_docs_web_and_mixed_changes(self):
        self.assertFalse(any(ci_plan.plan({"docs/guide.md", "README.md"}).values()))
        web = ci_plan.plan({"web/src/App.vue"})
        self.check_go(web, [], [])
        self.assertTrue(web["server-image"] and web["minimal-feature-build"])
        self.assertFalse(any(p.get("bindings") for p in web["real-backend-e2e"]["include"]))
        mixed = ci_plan.plan({"web/scripts/build.mjs", "sandbox-gateway/gateway/main.go"})
        self.check_go(mixed, ["gateway", "link"], ["gateway", "link"])
        self.assertEqual([p["profile"] for p in mixed["real-backend-e2e"]["include"] if p.get("bindings")], ["full"])

    def test_artifact_profiles_share_browser_jobs_only_when_minimal_build_runs(self):
        for path in ("sandbox-gateway/gateway/go.sum", "web/package.json", "plugins/agent/plugin.yaml"):
            with self.subTest(path=path):
                jobs = ci_plan.plan({path})
                profiles = jobs["real-backend-e2e"]["include"]
                self.assertCountEqual([p["profile"] for p in profiles],
                                      ["full", "development", "headless", "minimal", "core-only", "without-page-harness"])
                self.assertCountEqual([p["profile"] for p in profiles if p.get("browser")],
                                      ["full", "development", "without-page-harness"])
                extra = [p for p in profiles if p.get("extra")]
                self.assertTrue(all(p.get("browser") for p in extra))
                expected = ["web-without-artifact", "web-without-artifact-with-reference"]
                image = not path.startswith("sandbox-gateway/gateway/")
                self.assertCountEqual([p["extra"] for p in extra], expected if image else [])
                self.assertEqual(jobs["minimal-feature-build"], image)
                self.assertEqual(jobs["server-image"], image)

    def test_merge_diff_retains_deleted_paths_and_excludes_base_branch_changes(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)

            def git(*args):
                subprocess.run(["git", "-c", "user.name=CI", "-c", "user.email=ci@example.org", "-c", "commit.gpgsign=false",
                                *args], cwd=root, check=True, stdout=subprocess.DEVNULL)

            def read_plan(event):
                output = root / "output"
                output.write_text("")
                env = dict(os.environ, GITHUB_EVENT_NAME=event, GITHUB_OUTPUT=str(output))
                subprocess.run([sys.executable, ci_plan.__file__, "plan"], cwd=root, env=env,
                               check=True, stdout=subprocess.DEVNULL)
                key, value = output.read_text().strip().split("=", 1)
                self.assertEqual(key, "plan")
                return json.loads(value)

            git("init", "-q", "-b", "main")
            (root / "go.sum").write_text("change\n")
            git("add", "go.sum")
            git("commit", "-qm", "base")
            self.assertEqual(read_plan("pull_request"), ci_plan.plan(set()))
            git("checkout", "-qb", "topic")
            git("mv", "go.sum", "notes\nfile")
            git("commit", "-qm", "rename")
            git("checkout", "-q", "main")
            (root / "start.sh").touch()
            git("add", "start.sh")
            git("commit", "-qm", "unrelated gateway change")
            git("merge", "-q", "--no-edit", "topic")
            self.assertEqual(read_plan("pull_request"), ci_plan.plan({"go.sum"}))
            self.assertEqual(read_plan("push"), ci_plan.plan(set()))

    def successful_run(self, path):
        plan = ci_plan.plan({path})
        needs = {name: {"result": "success" if job else "skipped"} for name, job in plan.items()}
        needs["gate"] = {"result": "success"}
        needs["changes"] = {"result": "success", "outputs": {"plan": json.dumps(plan)}}
        return needs

    def test_gate_allows_planned_skips_for_docs(self):
        needs = self.successful_run("docs/guide.md")
        with redirect_stdout(StringIO()):
            ci_plan.verify(needs)
            needs["go-race"]["result"] = "success"
            with self.assertRaises(ValueError):
                ci_plan.verify(needs)

    def test_logging_contract(self):
        for path in ("cmd/grasp/main.go", "kernel/errors/error.go", "plugins/new/business.go",
                     "sandbox-gateway/link/stream.go", "sandbox-gateway/gateway/internal/api/handlers.go",
                     "internal/logguard/testdata/sites.tsv", ".github/scripts/check-logging.py",
                     ".github/scripts/test-check-logging.py"):
            self.assertTrue(ci_plan.plan({path})["logging-contract"], path)
        self.assertFalse(ci_plan.plan({"docs/guide.md"})["logging-contract"])
        needs = self.successful_run("plugins/new/business.go")
        for result in ("skipped", "cancelled", "failure"):
            with redirect_stdout(StringIO()), self.assertRaisesRegex(ValueError, "logging-contract"):
                ci_plan.verify({**needs, "logging-contract": {"result": result}})

    def test_gate_requires_selected_jobs(self):
        needs = self.successful_run("go.mod")
        with redirect_stdout(StringIO()):
            ci_plan.verify(needs)
            for name, result in (("go-race", "skipped"), ("server-image", "cancelled"),
                                 ("minimal-feature-build", "failure"), ("changes", "skipped"), ("gate", "failure")):
                with self.subTest(name=name), self.assertRaises(ValueError):
                    ci_plan.verify({**needs, name: {"result": result}})
            del needs["go-hygiene"]
            with self.assertRaises(ValueError):
                ci_plan.verify(needs)


if __name__ == "__main__":
    unittest.main()
