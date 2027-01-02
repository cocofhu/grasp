#!/usr/bin/env python3
"""Exercise the PR policy workflow with an offline Git repository."""

import json
import os
from pathlib import Path
import subprocess
import tempfile
import textwrap
import unittest


GITHUB = Path(__file__).resolve().parents[1]
POLICY = ".github/pr-policy.json"
SCRIPT = ".github/scripts/pr_policy.py"
ARCHGUARD = "internal/archguard/allowlist.json"
ENUMGUARD = "internal/enumguard/allowlist.json"
FIELD_ALLOWLIST = "internal/enumguard/field_allowlist.json"
I18NGUARD = "internal/i18nguard/allowlist.json"
COMMENT_ALLOWLIST = "internal/i18nguard/comment_allowlist.json"
ROUTES = "plugins/http/router/route_allowlist.json"
SCHEMA = "plugins/storage/database/testdata/schema/postgres.golden"
MANIFEST = "architecture.json"
WORKFLOW_COMMAND = textwrap.dedent(
    (GITHUB / "workflows/pr-policy.yml")
    .read_text(encoding="utf-8")
    .split("      - name: Check PR policy\n", 1)[1]
    .split("        run: |\n", 1)[1]
    .split("\n      - ", 1)[0]
)
BODY = "var values = []int{\n" + "".join(f"\t{index},\n" for index in range(300)) + "}\n"
GO_FILE = "//go:build linux\n\npackage legacy\n\nimport \"context\"\n\n" + BODY


class PRPolicyTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.directory = Path(temp.name)
        self.repo = self.directory / "repo"
        self.repo.mkdir()
        self.git("init", "-q", "--template=")
        self.git("config", "user.name", "Policy Fixture")
        self.git("config", "user.email", "fixture@example.test")
        self.git("config", "commit.gpgsign", "false")
        self.git("config", "core.filemode", "true")
        self.write("README.md", "fixture\n")
        self.initial = self.commit("initial repository")

    def git(self, *args):
        return subprocess.check_output(["git", *args], cwd=self.repo, text=True).strip()

    def write(self, path, contents):
        file = self.repo / path
        file.parent.mkdir(parents=True, exist_ok=True)
        file.write_text(contents, encoding="utf-8")

    def rename(self, old, new):
        to = self.repo / new
        to.parent.mkdir(parents=True, exist_ok=True)
        (self.repo / old).rename(to)

    def write_json(self, path, value):
        self.write(path, json.dumps(value, ensure_ascii=False))

    def install(self):
        for filename in (POLICY, SCRIPT):
            self.write(filename, (GITHUB.parent / filename).read_text(encoding="utf-8"))

    def commit(self, subject):
        self.git("add", "-A")
        self.git("commit", "-qm", subject)
        return self.git("rev-parse", "HEAD")

    def merge_candidate(self, base, head):
        self.git("checkout", "--quiet", "--detach", base)
        self.git("merge", "-q", "--no-ff", "--no-edit", head)
        return self.git("rev-parse", "HEAD")

    def run_policy(self, base, head, *labels, branch="release/modules", candidate=None):
        event = self.directory / "pull_request.json"
        event.write_text(json.dumps({
            "pull_request": {
                "base": {"sha": base, "ref": branch},
                "head": {"sha": head},
                "labels": [{"name": label} for label in labels],
            },
        }), encoding="utf-8")
        summary = self.directory / "summary.md"
        summary.write_text("", encoding="utf-8")
        result = subprocess.run(
            ["bash", "-e", "-c", WORKFLOW_COMMAND],
            cwd=self.repo, text=True, capture_output=True, check=False,
            env={
                **os.environ,
                "PR_BASE": base,
                "PR_HEAD": head,
                "PR_BASE_REF": branch,
                "PR_CANDIDATE": candidate or self.merge_candidate(base, head),
                "GITHUB_EVENT_PATH": str(event),
                "GITHUB_STEP_SUMMARY": str(summary),
            },
        )
        return result, summary.read_text(encoding="utf-8")

    def assert_passes(self, result):
        self.assertEqual(result.returncode, 0, result.stderr + result.stdout)

    def assert_fails(self, result, *messages):
        self.assertEqual(result.returncode, 1, result.stderr + result.stdout)
        for message in messages:
            self.assertIn(message, result.stderr)

    def test_release_bootstrap_uses_first_policy_and_requires_label(self):
        self.install()
        head = self.commit("install policy")
        failed, report = self.run_policy(self.initial, head)
        self.assert_fails(failed, POLICY, SCRIPT, "arch-exception")
        self.assertIn(f"| `{ROUTES}` | 0 | 0 |", report)
        self.assert_passes(self.run_policy(self.initial, head, "arch-exception")[0])

    def test_main_bootstraps_from_the_head_policy(self):
        self.install()
        installed = self.commit("install policy")
        failed, report = self.run_policy(self.initial, installed, branch="main")
        self.assert_fails(failed, POLICY, SCRIPT, "arch-exception")
        self.assertIn("bootstraps from the PR head", report)
        self.assert_passes(self.run_policy(self.initial, installed, "arch-exception", branch="main")[0])
        self.write("AGENTS.md", "changed\n")
        head = self.commit("edit a rule")
        self.assert_fails(self.run_policy(installed, head, branch="main")[0], "AGENTS.md", "arch-exception")

    def test_current_base_supplies_script_and_label_config(self):
        self.install()
        base = self.commit("install policy")
        self.write(SCRIPT, "raise SystemExit('candidate policy must not run')\n")
        config = json.loads((self.repo / POLICY).read_text(encoding="utf-8"))
        config["labels"]["architecture"] = "different-label"
        self.write_json(POLICY, config)
        head = self.commit("adjust policy")
        failed, _ = self.run_policy(base, head, "different-label")
        self.assert_fails(failed, POLICY, SCRIPT, "arch-exception")
        self.assertNotIn("candidate policy must not run", failed.stderr)
        self.assert_passes(self.run_policy(base, head, "arch-exception")[0])

    def test_divergent_base_preserves_protected_paths_and_allowlists(self):
        self.install()
        common = self.commit("install policy")
        self.write(MANIFEST, "{}\n")
        self.write_json(ARCHGUARD, {"internal/engine": "6001: current cap"})
        base = self.commit("base-only guard changes")
        self.git("checkout", "--quiet", "--detach", common)
        self.write("README.md", "proposal\n")
        head = self.commit("change a readme")
        result, report = self.run_policy(base, head)
        self.assert_passes(result)
        self.assertIn(f"| `{ARCHGUARD}` | 0 | 0 |", report)
        self.assertNotIn(MANIFEST, result.stderr)
        self.assert_fails(self.run_policy(base, head, candidate=head)[0], "tested merge")

    def manifest(self, **modules):
        return {
            "layers": ["platform", "domain", "app"],
            "unitsOfWork": ["internal/app/work.go#Work.Run"],
            "packages": {"internal/api": "artifact"},
            "modules": modules or {
                "artifact": {"layer": "domain", "deps": [], "dir": "plugins/artifact"},
                "run": {"layer": "domain", "deps": [], "dir": "internal/run"},
            },
        }

    def test_manifest_registrations_pass_without_label(self):
        self.install()
        manifest = self.manifest()
        self.write_json(MANIFEST, manifest)
        base = self.commit("install policy and manifest")
        artifact = manifest["modules"]["artifact"]
        manifest["packages"]["internal/conversationwire/artifact/api"] = "artifact"
        artifact["routes"] = ["/api/artifacts"]
        manifest["packages"]["cmd/run"] = "run"
        self.write_json(MANIFEST, manifest)
        head = self.commit("register new artifact code")
        result, report = self.run_policy(base, head)
        self.assert_passes(result)
        self.assertIn(f"`{MANIFEST}`: 3 new registrations, 0 changes", report)

    def test_new_override_cannot_move_an_inherited_package(self):
        self.install()
        manifest = self.manifest()
        self.write_json(MANIFEST, manifest)
        self.write("plugins/artifact/worker/x.go", "package worker\n")
        base = self.commit("existing worker belongs to artifact")
        manifest["packages"]["plugins/artifact/worker"] = "run"
        self.write_json(MANIFEST, manifest)
        head = self.commit("override existing owner")
        self.assert_fails(self.run_policy(base, head)[0], "transferred package 'plugins/artifact/worker'")
        self.assert_passes(self.run_policy(base, head, "arch-exception")[0])

    def test_manifest_structure_changes_need_label(self):
        self.install()
        manifest = self.manifest()
        self.write_json(MANIFEST, manifest)
        base = self.commit("install policy and manifest")
        manifest["layers"].append("entry")
        manifest["modules"]["artifact"]["deps"] = ["run"]
        manifest["modules"]["share"] = {"layer": "domain", "deps": [], "dir": "plugins/identity/share"}
        self.write_json(MANIFEST, manifest)
        head = self.commit("change the architecture")
        failed, report = self.run_policy(base, head)
        self.assert_fails(
            failed,
            "changed top-level 'layers'",
            "changed 'deps' of module 'artifact'",
            "added module 'share'",
            "arch-exception",
        )
        self.assertNotIn("unitsOfWork", failed.stderr)
        self.assertIn("0 new registrations, 3 changes", report)
        self.assert_passes(self.run_policy(base, head, "arch-exception")[0])

    def test_manifest_moving_or_removing_entries_needs_label(self):
        self.install()
        manifest = self.manifest()
        self.write_json(MANIFEST, manifest)
        base = self.commit("install policy and manifest")
        manifest["packages"]["internal/api"] = "run"
        manifest["modules"]["run"]["dir"] = "internal/other"
        self.write_json(MANIFEST, manifest)
        head = self.commit("move a package and change the root")
        failed, report = self.run_policy(base, head)
        self.assert_fails(
            failed,
            "removed 'internal/api' from 'paths' of module 'artifact'",
            "changed 'dir' of module 'run'",
        )
        self.assertIn("2 new registrations, 3 changes", report)
        manifest["modules"].pop("run")
        manifest["packages"].clear()
        self.write_json(MANIFEST, manifest)
        removed = self.commit("remove a module")
        self.assert_fails(self.run_policy(base, removed)[0], "removed module 'run'")
        self.assert_passes(self.run_policy(base, removed, "arch-exception")[0])

    def test_plugin_manifest_compares_resolved_paths(self):
        self.install()
        manifest = self.manifest()
        self.write_json(MANIFEST, manifest)
        base = self.commit("install policy and manifest")
        local = manifest["modules"].pop("artifact")
        local["dir"] = "."
        self.write_json(MANIFEST, manifest)
        file = "plugins/artifact/architecture.json"
        self.write_json(file, {"modules": {"artifact": local}})
        split = self.commit("move declaration to the owning plugin")
        result, report = self.run_policy(base, split)
        self.assert_passes(result)
        self.assertNotIn("Module manifest", report)
        local["deps"] = ["run"]
        self.write_json(file, {"modules": {"artifact": local}, "packages": {"extra": "run"}})
        head = self.commit("change one module")
        failed, report = self.run_policy(split, head)
        self.assert_fails(failed, "changed 'deps' of module 'artifact'", "arch-exception")
        self.assertIn("1 new registrations, 1 changes", report)

    def test_plugin_cannot_override_other_owners_or_global_rules(self):
        self.install()
        self.write_json(MANIFEST, self.manifest())
        base = self.commit("install manifest")
        for local, message in [
            ({"modules": {"run": {"dir": "."}}}, "duplicate module"),
            ({"packages": {"../other": "run"}}, "invalid package"),
            ({"layers": []}, "global architecture"),
            ({"packages": {"routes": "stray"}}, "unknown module"),
        ]:
            self.write_json("plugins/new/architecture.json", local)
            head = self.commit("malformed plugin")
            self.assert_fails(self.run_policy(base, head, "arch-exception")[0], message)

    def test_invalid_manifest_fails_even_with_label(self):
        self.install()
        self.write_json(MANIFEST, self.manifest())
        base = self.commit("install policy and manifest")
        self.write(MANIFEST, '{"modules": {"a": {}, "a": {}}}')
        head = self.commit("duplicate a module")
        result, _ = self.run_policy(base, head, "arch-exception")
        self.assert_fails(result, MANIFEST, "duplicate JSON key 'a'")

    def test_codeowners_cover_protected_paths(self):
        config = json.loads((GITHUB / "pr-policy.json").read_text(encoding="utf-8"))
        owned = [
            line.split()[0].lstrip("/")
            for line in (GITHUB / "CODEOWNERS").read_text(encoding="utf-8").splitlines()
            if line.strip() and not line.startswith("#")
        ]

        def covered(path):
            path = path.removesuffix("/**")
            return any(path == entry.rstrip("/") or path.startswith(entry) and entry.endswith("/") for entry in owned)

        manifest = config["manifest"]
        paths = [*config["protected_paths"], *config["allowlists"], manifest["architecture"], manifest["plugins"]]
        paths.append(config["schema_snapshot"].rpartition("/")[0] + "/")
        self.assertEqual([path for path in paths if not covered(path)], [])

    def test_protected_directory_and_both_sides_of_a_rename(self):
        self.install()
        self.write("AGENTS.md", "existing rules\n")
        base = self.commit("install policy")
        self.rename("AGENTS.md", "retired-rules.md")
        nested_script = ".github/scripts/guards/new.py"
        self.write(nested_script, "# nested script\n")
        self.write("web/AGENTS.md", "not root rules\n")
        head = self.commit("move and edit policies")
        result, _ = self.run_policy(base, head, "schema-change")
        self.assert_fails(result, "'AGENTS.md'", nested_script, "arch-exception")
        self.assertNotIn("web/AGENTS.md", result.stderr)
        self.assert_passes(self.run_policy(base, head, "arch-exception")[0])

    def test_lists_report_additions_removals_and_both_kinds_of_caps(self):
        self.install()
        self.write_json(ARCHGUARD, {
            "internal/engine": "7200: package cap",
            "internal/conversationwire/artifact/api": "45: API cap",
            "internal/other/api": "50: API cap",
        })
        self.write_json(ENUMGUARD, {"old": "enum reason"})
        self.write_json(FIELD_ALLOWLIST, {"unchanged": "field reason"})
        self.write_json(I18NGUARD, {"stays": "original reason", "old translation": "removed"})
        base = self.commit("existing allowlists")
        self.write_json(ARCHGUARD, {
            "internal/engine": "7300: larger package cap",
            "internal/conversationwire/artifact/api": "46: larger API cap",
            "internal/other/api": "49: smaller API cap",
        })
        self.write_json(ENUMGUARD, {"new": "enum reason"})
        self.write_json(I18NGUARD, {"stays": "updated reason"})
        head = self.commit("propose allowlist updates")
        result, report = self.run_policy(base, head)
        self.assert_fails(result, "'new'", "'internal/engine' from 7200 to 7300", "'internal/conversationwire/artifact/api' from 45 to 46")
        self.assertNotIn("internal/other/api", result.stderr)
        self.assertIn(f"| `{ARCHGUARD}` | 0 | 0 |", report)
        self.assertIn(f"| `{ENUMGUARD}` | 1 | 1 |", report)
        self.assertIn(f"| `{FIELD_ALLOWLIST}` | 0 | 0 |", report)
        self.assertIn(f"| `{I18NGUARD}` | 0 | 1 |", report)
        allowed, allowed_report = self.run_policy(base, head, "arch-exception")
        self.assert_passes(allowed)
        self.assertIn(f"| `{ENUMGUARD}` | 1 | 1 |", allowed_report)

    def test_route_first_registration_then_removal(self):
        self.install()
        # Exercise the allowlist rule before the route file is itself protected.
        config = json.loads((self.repo / POLICY).read_text(encoding="utf-8"))
        config["protected_paths"] = [path for path in config["protected_paths"] if path != ROUTES]
        self.write_json(POLICY, config)
        base = self.commit("install policy")
        self.write_json(ROUTES, {"GET /api/legacy": "pending documentation"})
        registered = self.commit("register existing routes")
        failed, report = self.run_policy(base, registered)
        self.assert_fails(failed, ROUTES, "GET /api/legacy", "arch-exception")
        self.assertIn(f"| `{ROUTES}` | 1 | 0 |", report)
        self.assert_passes(self.run_policy(base, registered, "arch-exception")[0])
        self.git("checkout", "--quiet", "--detach", registered)
        self.write_json(ROUTES, {})
        head = self.commit("document legacy route")
        reduced, report = self.run_policy(registered, head)
        self.assert_passes(reduced)
        self.assertIn(f"| `{ROUTES}` | 0 | 1 |", report)

    def test_removing_protected_route_entries_requires_label(self):
        self.install()
        self.write_json(ROUTES, {"GET /api/legacy": "pending documentation"})
        base = self.commit("existing routes under protection")
        self.write_json(ROUTES, {})
        head = self.commit("document the protected route")
        blocked, report = self.run_policy(base, head)
        self.assert_fails(blocked, ROUTES, "protected path changed", "arch-exception")
        self.assertIn(f"| `{ROUTES}` | 0 | 1 |", report)
        self.assert_passes(self.run_policy(base, head, "arch-exception")[0])

    def test_invalid_allowlist_is_not_treated_as_absent(self):
        self.install()
        base = self.commit("install policy")
        self.write(ROUTES, '{"GET /path": "one", "GET /path": "two"}')
        head = self.commit("invalid allowlist")
        failed, report = self.run_policy(base, head, "arch-exception")
        self.assert_fails(failed, ROUTES, "duplicate JSON key")
        self.assertIn(f"| `{ROUTES}` | — | — |", report)

    def test_english_documentation_checks_and_templates_are_protected(self):
        self.install()
        base = self.commit("install doc guard policy")
        paths = (
            "internal/docguard/documentation_test.go",
            "internal/i18nguard/comments_test.go",
            "docs/dev/module-template.md",
            "docs/dev/seam-template.md",
            COMMENT_ALLOWLIST,
        )
        for filename in paths:
            self.write(filename, "{}\n" if filename == COMMENT_ALLOWLIST else "updated guard\n")
        head = self.commit("change English documentation rules")
        self.assert_fails(self.run_policy(base, head)[0], *paths)
        self.assert_passes(self.run_policy(base, head, "arch-exception")[0])

    def test_comment_allowlist_rejects_new_content_and_duplicate_occurrences(self):
        self.install()
        old_comment, new_comment = "a" * 64, "b" * 64
        key = "server/old.go#" + old_comment
        self.write_json(COMMENT_ALLOWLIST, {key: "1: Existing comment."})
        base = self.commit("register existing comment")
        self.write_json(COMMENT_ALLOWLIST, {
            key: "2: Duplicated comment.",
            "server/new.go#" + new_comment: "1: New comment.",
        })
        head = self.commit("increase comment exceptions")
        failed, _ = self.run_policy(base, head, "arch-exception")
        self.assert_fails(failed, "increased from 1 to 2", "increased from 0 to 1")

    def test_comment_allowlist_accepts_moving_existing_content(self):
        self.install()
        fingerprint = "a" * 64
        self.write_json(COMMENT_ALLOWLIST, {"server/old.go#" + fingerprint: "2: Existing comments."})
        base = self.commit("register existing comments")
        self.write_json(COMMENT_ALLOWLIST, {"server/new.go#" + fingerprint: "1: Remaining comment."})
        head = self.commit("move one comment and translate the other")
        self.assert_fails(self.run_policy(base, head)[0], COMMENT_ALLOWLIST, "arch-exception")
        allowed, report = self.run_policy(base, head, "arch-exception")
        self.assert_passes(allowed)
        self.assertIn(f"| `{COMMENT_ALLOWLIST}` | 1 | 1 |", report)

    def test_first_comment_allowlist_registration_needs_only_the_label(self):
        self.install()
        base = self.commit("policy without a comment allowlist")
        self.write_json(COMMENT_ALLOWLIST, {"server/old.go#" + "a" * 64: "3: Existing comments."})
        head = self.commit("register existing comments")
        self.assert_fails(self.run_policy(base, head)[0], COMMENT_ALLOWLIST, "added allowlist key")
        allowed, report = self.run_policy(base, head, "arch-exception")
        self.assert_passes(allowed)
        self.assertIn(f"| `{COMMENT_ALLOWLIST}` | 1 | 0 |", report)

    def test_schema_uses_its_own_label(self):
        self.install()
        self.write(SCHEMA, "original\n")
        base = self.commit("create schema")
        self.write(SCHEMA, "different\n")
        self.write(SCHEMA.replace("postgres.golden", "other/nested.golden"), "unregistered path\n")
        head = self.commit("change schema")
        failed, _ = self.run_policy(base, head, "arch-exception")
        self.assert_fails(failed, SCHEMA, "schema-change")
        self.assertNotIn("nested.golden", failed.stderr)
        self.assert_passes(self.run_policy(base, head, "schema-change")[0])

    def test_move_allows_high_similarity_rename_and_go_header_updates(self):
        self.install()
        self.write("server/old/a.go", GO_FILE)
        self.write("server/old/b.go", "package old\n\nimport \"fmt\"\n\n" + BODY)
        self.write("server/old/data.txt", "unchanged\n")
        base = self.commit("create move fixture")
        self.rename("server/old/a.go", "server/new/a.go")
        self.write("server/new/a.go", GO_FILE.replace("package legacy", "package arrivals").replace(
            'import "context"', 'import (\n\t. "fmt"\n\t_ "unsafe"\n\tctx `context`\n)',
        ))
        self.write("server/old/b.go", 'package new; import alias "fmt";\n\n' + BODY)
        self.rename("server/old/data.txt", "server/new/data.txt")
        head = self.commit("move: relocate package")
        self.assert_passes(self.run_policy(base, head)[0])

    def test_move_rejects_body_content_modes_and_low_similarity_even_if_labeled(self):
        self.install()
        for name in ("logic.go", "tags.go", "mode.go", "comments.go", "layout.go"):
            self.write("server/" + name, GO_FILE)
        self.write("server/tiny.go", "package old\n")
        self.write("server/data.txt", BODY)
        base = self.commit("create move fixture")
        self.rename("server/logic.go", "new/logic.go")
        self.write("new/logic.go", GO_FILE.replace("\t100,", "\t900,"))
        self.write("server/tags.go", GO_FILE.replace("//go:build linux", "//go:build darwin"))
        self.write("server/comments.go", GO_FILE.replace('import "context"', 'import "context" // different comment'))
        self.write("server/layout.go", GO_FILE.replace("\t100,", "  100,"))
        (self.repo / "server/mode.go").chmod(0o755)
        self.rename("server/tiny.go", "new/tiny.go")
        self.write("new/tiny.go", "package newly_different\n")
        self.rename("server/data.txt", "new/data.txt")
        self.write("new/data.txt", BODY.replace("\t100,", "\t900,"))
        head = self.commit("move: combines code changes")
        failed, _ = self.run_policy(base, head, "arch-exception", "schema-change")
        self.assert_fails(
            failed, "new/logic.go", "server/tags.go", "server/comments.go", "server/layout.go",
            "server/mode.go", "file mode changed", "new/data.txt",
            "server/tiny.go", "new/tiny.go", "at least 90% similarity",
            "changed content outside Go package and import declarations", "split this commit",
        )

    def test_move_rejects_a_changed_cgo_preamble_even_with_identical_comments(self):
        self.install()
        original = 'package legacy\n\n/* int count; */\nimport "C"\n\n' + BODY
        self.write("server/cgo.go", original)
        base = self.commit("create cgo fixture")
        self.write("server/cgo.go", original.replace('*/\nimport', '*/\n\nimport'))
        head = self.commit("move: alter cgo comment attachment")
        self.assert_fails(self.run_policy(base, head)[0], "server/cgo.go", "split this commit")

    def test_move_rejects_a_malformed_alias_declaration(self):
        self.install()
        self.write("server/alias.go", GO_FILE)
        base = self.commit("create alias fixture")
        self.write("server/alias.go", GO_FILE.replace('import "context"', 'import ctx\n"context"'))
        head = self.commit("move: invalid alias")
        self.assert_fails(self.run_policy(base, head)[0], "server/alias.go", "could not verify")

    def test_move_checks_intermediate_commits_even_if_net_change_is_reverted(self):
        self.install()
        self.write("server/original.go", GO_FILE)
        base = self.commit("create move fixture")
        self.write("server/original.go", GO_FILE.replace("\t100,", "\t900,"))
        self.commit("move: alter a value")
        self.write("server/original.go", GO_FILE)
        head = self.commit("restore value")
        self.assert_fails(self.run_policy(base, head)[0], "server/original.go", "split this commit")

    def test_go_body_only_change_in_an_ordinary_commit_is_allowed(self):
        self.install()
        self.write("server/original.go", GO_FILE)
        base = self.commit("create source")
        self.write("server/original.go", GO_FILE.replace("\t100,", "\t900,"))
        head = self.commit("test: ordinary commit")
        self.assert_passes(self.run_policy(base, head)[0])


if __name__ == "__main__":
    unittest.main()
