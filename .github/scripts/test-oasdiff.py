#!/usr/bin/env python3
"""Exercise the OpenAPI comparison and pinned downloader without the network."""

from copy import deepcopy
import io
import json
import os
from pathlib import Path
import subprocess
import tarfile
import tempfile
import textwrap
import unittest


SCRIPT = Path(__file__).resolve().with_name("oasdiff.sh")
WORKFLOW = SCRIPT.parent.parent / "workflows" / "pr-policy.yml"
WORKFLOW_COMMAND = textwrap.dedent(
    WORKFLOW.read_text(encoding="utf-8")
    .split("      - name: Check OpenAPI compatibility (oasdiff)\n", 1)[1]
    .split("        run: |\n", 1)[1]
    .split("\n      - ", 1)[0]
)
ASSETS = {
    "linux_amd64": "38e86350eac8a1cb6e0dfe2e87b0fee04ebb44f552e2db693ce7284cbaed9462",
    "linux_arm64": "6a61b7ae41de86fd9b2dcf3ef082ac8394fc1a34e26e6ad9f047578f944d0987",
    "darwin_all": "3c07a587a766a391bbf13cae77458ae41d139280f226ea9df02ec49138e644f8",
}
MOCK_COMMAND = rb"""#!/usr/bin/env python3
import os
from pathlib import Path
import shutil
import sys

root = Path(os.environ["OASDIFF_TEST_ROOT"])
command = Path(sys.argv[0]).name
args = sys.argv[1:]
if command == "curl":
    asset = os.environ["OASDIFF_TEST_ASSET"]
    url = f"https://github.com/oasdiff/oasdiff/releases/download/v1.42.0/oasdiff_1.42.0_{asset}.tar.gz"
    assert args[:-1] == ["-fsSL", "--connect-timeout", "15", "--max-time", "60", url, "-o"], args
    calls = root / "download-calls"
    attempt = int(calls.read_text()) + 1 if calls.exists() else 1
    calls.write_text(str(attempt))
    if attempt <= int(os.environ["OASDIFF_TEST_DOWNLOAD_FAILURES"]):
        sys.exit(22)
    shutil.copyfile(root / "download.tar.gz", args[-1])
elif command == "shasum":
    digest, filename = sys.stdin.read().strip().split(maxsplit=1)
    assert args == ["-a", "256", "--check"], args
    assert digest == os.environ["OASDIFF_TEST_DIGEST"], digest
    assert Path(filename).is_file(), filename
    sys.exit(int(os.environ["OASDIFF_TEST_CHECKSUM_FAILURE"]))
elif command == "uname":
    print(os.environ[{"-s": "OASDIFF_TEST_OS", "-m": "OASDIFF_TEST_ARCH"}[args[0]]])
elif command == "sleep":
    assert args in (["2"], ["4"]), args
elif command == "oasdiff-1.42.0":
    if args[0] == "flatten":
        assert args[2:] == ["--allow-external-refs=false", "--format", "json"], args
        spec = Path(args[1]).read_text()
        print(spec if spec.startswith("{") else '{"paths": {}}')
        sys.exit(0)
    if args[0] == "validate":
        assert args[2:] == ["--allow-external-refs=false"], args
        (root / "connect-projection").write_text(Path(args[1]).read_text())
        sys.exit(0)
    assert args[0] == "--config" and args[2] == "breaking", args
    assert Path(args[1]).read_text() == "{}\n", args
    assert args[5:] == ["--allow-external-refs=false", "--fail-on", "WARN", "--format", "markdown"], args
    with (root / "comparison-calls").open("a") as log:
        log.write(Path(args[3]).read_text() + " -> " + Path(args[4]).read_text() + "\n")
    status = int(os.environ["OASDIFF_TEST_COMPARISON_EXIT"])
    if status == 1 and os.environ["OASDIFF_TEST_EMPTY_REPORT"] == "0":
        print("### GET /fixture\n- API path removed without deprecation")
    if status > 1:
        print("fixture comparison error", file=sys.stderr)
    sys.exit(status)
else:
    raise AssertionError(command)
"""


class TestOasdiff(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory(prefix="grasp-oasdiff-test.")
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)
        self.repo = self.root / "repo"
        self.repo.mkdir()
        self.spec = self.repo / "server" / "openapi.yaml"
        self.spec.parent.mkdir()
        self.cache = self.root / "cache"
        self.bin = self.cache / "grasp-ci" / "oasdiff-1.42.0"
        self.summary = self.root / "summary"
        self.downloads = self.root / "download-calls"
        self.comparisons = self.root / "comparison-calls"
        self.archive = self.root / "download.tar.gz"

        tools = self.root / "tools"
        tools.mkdir()
        for name in ("curl", "shasum", "uname", "sleep"):
            executable = tools / name
            executable.write_bytes(MOCK_COMMAND)
            executable.chmod(0o755)
        with tarfile.open(self.archive, "w:gz") as archive:
            member = tarfile.TarInfo("oasdiff")
            member.mode = 0o755
            member.size = len(MOCK_COMMAND)
            archive.addfile(member, io.BytesIO(MOCK_COMMAND))
        self.env = {
            **os.environ,
            "PATH": str(tools) + os.pathsep + os.environ["PATH"],
            "XDG_CACHE_HOME": str(self.cache),
            "GITHUB_STEP_SUMMARY": str(self.summary),
            "GIT_CONFIG_GLOBAL": os.devnull,
            "GIT_CONFIG_NOSYSTEM": "1",
            "GIT_AUTHOR_NAME": "Grasp test",
            "GIT_AUTHOR_EMAIL": "grasp-test@example.invalid",
            "GIT_COMMITTER_NAME": "Grasp test",
            "GIT_COMMITTER_EMAIL": "grasp-test@example.invalid",
            "OASDIFF_ARCH_EXCEPTION": "false",
            "OASDIFF_TEST_ROOT": str(self.root),
            "OASDIFF_TEST_OS": "Linux",
            "OASDIFF_TEST_ARCH": "x86_64",
            "OASDIFF_TEST_ASSET": "linux_amd64",
            "OASDIFF_TEST_DIGEST": ASSETS["linux_amd64"],
            "OASDIFF_TEST_DOWNLOAD_FAILURES": "0",
            "OASDIFF_TEST_CHECKSUM_FAILURE": "0",
            "OASDIFF_TEST_COMPARISON_EXIT": "0",
            "OASDIFF_TEST_EMPTY_REPORT": "0",
        }
        self.git("init", "--quiet", "--initial-branch=base")
        self.spec.write_text("ancestor spec")
        self.base = self.commit("Ancestor")
        self.spec.write_text("changed spec")
        self.candidate = self.commit("Changed")

    def git(self, *args):
        return subprocess.run(
            ["git", *args], cwd=self.repo, env=self.env, text=True, capture_output=True, check=True
        ).stdout.strip()

    def commit(self, message):
        self.git("add", "--all")
        self.git("commit", "--quiet", "-m", message)
        return self.git("rev-parse", "HEAD")

    def compare(self, *, base=None, candidate=None, labeled=False):
        env = {**self.env, "OASDIFF_ARCH_EXCEPTION": str(labeled).lower()}
        return subprocess.run(
            [str(SCRIPT), base or self.base, candidate or self.candidate],
            cwd=self.repo,
            env=env,
            text=True,
            capture_output=True,
        )

    def install_workflow_scripts(self):
        scripts = self.repo / ".github" / "scripts"
        scripts.mkdir(parents=True)
        for name in ("oasdiff.sh", "retry-network.sh", "oasdiff-connect.py"):
            (scripts / name).write_bytes(SCRIPT.with_name(name).read_bytes())
        return scripts

    def run_workflow_step(self, base, candidate):
        return subprocess.run(
            ["bash", "-e", "-c", WORKFLOW_COMMAND],
            cwd=self.repo,
            env={**self.env, "PR_BASE": base, "PR_CANDIDATE": candidate},
            text=True,
            capture_output=True,
        )

    def test_workflow_bootstrap_uses_candidate_snapshot(self):
        scripts = self.install_workflow_scripts()
        candidate = self.commit("Register the oasdiff checker")
        (scripts / "oasdiff.sh").write_text("exit 89")
        (scripts / "retry-network.sh").write_text("exit 89")
        result = self.run_workflow_step(self.base, candidate)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(self.comparisons.read_text(), "ancestor spec -> changed spec\n")

    def test_workflow_prefers_base_checker_and_downloader(self):
        scripts = self.install_workflow_scripts()
        base = self.commit("Register the oasdiff checker")
        (scripts / "oasdiff.sh").write_text("exit 89")
        (scripts / "retry-network.sh").write_text("exit 89")
        (scripts / "oasdiff-connect.py").write_text("raise SystemExit(89)")
        self.spec.write_text("new spec")
        candidate = self.commit("Change tooling and spec")
        result = self.run_workflow_step(base, candidate)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(self.comparisons.read_text(), "changed spec -> new spec\n")

    def write_split(self, document, paths, components):
        sources = self.repo / "server" / "openapi"
        (sources / "paths").mkdir(parents=True, exist_ok=True)
        (sources / "document.yaml").write_text(document)
        for name, text in paths.items():
            (sources / "paths" / name).write_text(text)
        (sources / "components.yaml").write_text(components)

    def test_split_sources_bundle_like_the_single_file(self):
        self.spec.write_text("openapi: 3.0.3\npaths:\n  /a: 1\n  /b:\n    x: 2\ncomponents:\n  c: 3\n")
        legacy = self.commit("Single file")
        self.spec.unlink()
        self.write_split("openapi: 3.0.3\n", {"b.yaml": "/b:\n  x: 2", "a.yaml": "/a: 1\n"}, "c: 3\n")
        split = self.commit("Split by module")
        result = self.compare(base=legacy, candidate=split)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("OpenAPI is unchanged.", result.stdout)
        self.assertFalse(self.comparisons.exists())
        self.write_split("openapi: 3.0.3\n", {"b.yaml": "/b:\n  x: 4\n"}, "c: 3\n")
        changed = self.commit("Change a module")
        result = self.compare(base=split, candidate=changed)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(
            self.comparisons.read_text(),
            "openapi: 3.0.3\npaths:\n  /a: 1\n  /b:\n    x: 2\ncomponents:\n  c: 3\n -> "
            "openapi: 3.0.3\npaths:\n  /a: 1\n  /b:\n    x: 4\ncomponents:\n  c: 3\n\n",
        )

    def write_plugin_sources(self):
        self.spec.unlink(missing_ok=True)
        http = self.repo / "plugins" / "http" / "openapi"
        (http / "components").mkdir(parents=True)
        (http / "document.yaml").write_text("openapi: 3.0.3\n")
        (http / "components" / "schemas.yaml").write_text("Error: {type: string}\n")
        feature = self.repo / "plugins" / "feature" / "openapi"
        (feature / "paths").mkdir(parents=True)
        (feature / "components").mkdir()
        (feature / "paths" / "feature.yaml").write_text("/test:\n  get: {}")
        (feature / "components" / "schemas.yaml").write_text("Item: {type: object}")
        return feature

    def test_plugin_sources_and_changed_component(self):
        scripts = self.install_workflow_scripts()
        adapter = scripts / "oasdiff-plugins.py"
        adapter.write_bytes(SCRIPT.with_name(adapter.name).read_bytes())
        feature = self.write_plugin_sources()
        base = self.commit("Plugin inputs")
        (feature / "components" / "schemas.yaml").write_text("Item: {type: string}")
        adapter.write_text("raise SystemExit(89)")
        candidate = self.commit("Change a plugin component")
        result = self.run_workflow_step(base, candidate)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("  /test:\n    get: {}", self.comparisons.read_text())
        self.assertIn("  schemas:\n    Item: {type: string}\n    Error:", self.comparisons.read_text())

    def test_migration_preserves_base_checker(self):
        scripts = self.install_workflow_scripts()
        self.spec.unlink()
        self.write_split("openapi: 3.0.3\n", {"a.yaml": "/a: 1"}, "schemas: {}")
        base = self.commit("Original split checker and spec")
        self.write_plugin_sources()
        adapter = scripts / "oasdiff-plugins.py"
        adapter.write_bytes(SCRIPT.with_name(adapter.name).read_bytes())
        (scripts / "oasdiff.sh").write_text("exit 89")
        candidate = self.commit("Move contract to plugins")
        before = self.git("count-objects", "-v")
        result = self.run_workflow_step(base, candidate)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(self.git("count-objects", "-v"), before)
        self.assertIn("  /a: 1", self.comparisons.read_text())
        self.assertIn("  /test:", self.comparisons.read_text())

    def test_unchanged_blob_skips_before_cache_and_download(self):
        (self.repo / "README.md").write_text("Unrelated edit")
        unchanged = self.commit("Unrelated edit")
        result = self.compare(base=self.candidate, candidate=unchanged)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("OpenAPI is unchanged.", self.summary.read_text())
        self.assertFalse(self.cache.exists())
        self.assertFalse(self.downloads.exists())

    def test_compares_event_base_to_actual_merge_candidate(self):
        self.git("switch", "--quiet", "-c", "incoming", self.base)
        self.spec.write_text("incoming branch spec")
        self.commit("Incoming spec edit")
        self.git("switch", "--quiet", "base")
        result = subprocess.run(
            ["git", "merge", "--no-commit", "--no-ff", "incoming"],
            cwd=self.repo, env=self.env, text=True, capture_output=True,
        )
        self.assertEqual(result.returncode, 1, result.stdout + result.stderr)
        self.spec.write_text("resolved merge spec")
        merge = self.commit("Resolve synchronization merge")
        self.assertEqual(len(self.git("show", "-s", "--format=%P", merge).split()), 2)
        self.spec.write_text("working tree spec")
        result = self.compare(base=self.candidate, candidate=merge)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(self.comparisons.read_text(), "changed spec -> resolved merge spec\n")
        self.assertIn("No breaking API changes.", self.summary.read_text())

    def test_retries_network_download_and_reuses_verified_cache(self):
        self.env["OASDIFF_TEST_DOWNLOAD_FAILURES"] = "1"
        first = self.compare()
        self.assertEqual(first.returncode, 0, first.stderr)
        self.assertIn("retrying", first.stderr)
        self.assertTrue(self.bin.is_file())
        self.env["OASDIFF_TEST_DOWNLOAD_FAILURES"] = "99"
        second = self.compare()
        self.assertEqual(second.returncode, 0, second.stderr)
        self.assertEqual(self.downloads.read_text(), "2")
        self.assertEqual(len(self.comparisons.read_text().splitlines()), 2)

    def test_selects_pinned_linux_arm_and_universal_mac_assets(self):
        for system, arch, asset in (
            ("Linux", "aarch64", "linux_arm64"),
            ("Darwin", "arm64", "darwin_all"),
            ("Darwin", "x86_64", "darwin_all"),
        ):
            with self.subTest(system=system, arch=arch):
                self.env.update(
                    OASDIFF_TEST_OS=system, OASDIFF_TEST_ARCH=arch,
                    OASDIFF_TEST_ASSET=asset, OASDIFF_TEST_DIGEST=ASSETS[asset],
                )
                result = self.compare()
                self.assertEqual(result.returncode, 0, result.stderr)
                self.bin.unlink()

    def test_exhausts_network_retries_with_original_status(self):
        self.env["OASDIFF_TEST_DOWNLOAD_FAILURES"] = "3"
        result = self.compare(labeled=True)
        self.assertEqual(result.returncode, 22, result.stderr)
        self.assertEqual(self.downloads.read_text(), "3")
        self.assertFalse(self.bin.exists())
        self.assertFalse(self.comparisons.exists())

    def test_checksum_exit_one_cannot_be_allowed(self):
        self.env["OASDIFF_TEST_CHECKSUM_FAILURE"] = "1"
        result = self.compare(labeled=True)
        self.assertEqual(result.returncode, 1, result.stderr)
        self.assertEqual(self.downloads.read_text(), "1")
        self.assertFalse(self.bin.exists())
        self.assertFalse(self.comparisons.exists())

    def test_bad_archive_is_not_retried_or_cached(self):
        self.archive.write_bytes(b"not a gzip archive")
        result = self.compare(labeled=True)
        self.assertNotEqual(result.returncode, 0, result.stderr)
        self.assertEqual(self.downloads.read_text(), "1")
        self.assertFalse(self.bin.exists())
        self.assertFalse(self.comparisons.exists())

    def test_breaking_report_is_retained_with_and_without_label(self):
        self.env["OASDIFF_TEST_COMPARISON_EXIT"] = "1"
        denied = self.compare()
        self.assertEqual(denied.returncode, 1, denied.stderr)
        self.assertIn("Breaking API changes detected.", self.summary.read_text())
        self.assertIn("API path removed without deprecation", self.summary.read_text())
        self.summary.unlink()
        allowed = self.compare(labeled=True)
        self.assertEqual(allowed.returncode, 0, allowed.stderr)
        self.assertIn("allowed by the arch-exception label.", self.summary.read_text())
        self.assertIn("API path removed without deprecation", self.summary.read_text())

    def test_comparison_exit_one_without_report_cannot_be_allowed(self):
        self.env.update(OASDIFF_TEST_COMPARISON_EXIT="1", OASDIFF_TEST_EMPTY_REPORT="1")
        result = self.compare(labeled=True)
        self.assertEqual(result.returncode, 1, result.stderr)
        self.assertIn("without an oasdiff report", self.summary.read_text())

    def test_comparison_error_retains_its_status_and_diagnostic_with_label(self):
        for exit_code in (100, 102, 123):
            with self.subTest(exit_code=exit_code):
                self.env["OASDIFF_TEST_COMPARISON_EXIT"] = str(exit_code)
                result = self.compare(labeled=True)
                self.assertEqual(result.returncode, exit_code, result.stderr)
                self.assertIn("fixture comparison error", result.stderr)
                self.assertIn(f"Comparison failed (exit {exit_code})", self.summary.read_text())

    def test_missing_blob_or_commit_cannot_be_allowed(self):
        self.spec.unlink()
        missing = self.commit("Delete spec")
        for candidate in (missing, "0123456789abcdef0123456789abcdef01234567"):
            with self.subTest(candidate=candidate):
                result = self.compare(candidate=candidate, labeled=True)
                self.assertNotEqual(result.returncode, 0, result.stderr)
                self.assertFalse(self.downloads.exists())

    def test_connect_projection_and_contract_are_checked_with_arch_exception(self):
        extension = "x-oai-additionalOperations"
        path = "/proxy/{target}"
        operation = {
            "operationId": "proxyConnect",
            "responses": {
                "204": {"description": "No content"},
                "502": {"$ref": "#/components/responses/Unavailable"},
            },
        }
        spec = {
            "openapi": "3.0.3",
            "info": {"title": "Proxy", "version": "1"},
            "servers": [{"url": "/"}],
            "security": [{"session": []}],
            "paths": {
                path: {
                    "get": {"operationId": "proxyGet", "responses": {"204": {"description": "No content"}}},
                    "parameters": [{"name": "target", "in": "path", "required": True, "schema": {"type": "string"}}],
                    extension: {"CONNECT": operation},
                },
            },
            "components": {
                "responses": {"Unavailable": {"description": "Upstream unavailable"}},
                "securitySchemes": {"session": {"type": "apiKey", "in": "cookie", "name": "grasp_session"}},
            },
        }
        self.spec.write_text(json.dumps(spec))
        registered = self.commit("Register CONNECT")
        addition = self.compare(candidate=registered)
        self.assertEqual(addition.returncode, 0, addition.stderr)
        self.assertIn("checked 0 existing and 1 new", addition.stdout)
        projection = json.loads((self.root / "connect-projection").read_text())
        self.assertEqual(projection["paths"][path], {"post": operation, "parameters": spec["paths"][path]["parameters"]})

        independent = deepcopy(spec)
        independent["info"]["version"] = "2"
        independent["paths"][path][extension]["CONNECT"]["summary"] = "Handle an existing connection"
        independent["paths"][path]["parameters"][0]["description"] = "Proxy target"
        independent["components"]["responses"]["Unavailable"]["description"] = "The upstream is unavailable"
        self.spec.write_text(json.dumps(independent))
        unchanged_contract = self.compare(base=registered, candidate=self.commit("Update independent metadata"))
        self.assertEqual(unchanged_contract.returncode, 0, unchanged_contract.stderr)
        self.assertIn("checked 1 existing and 0 new", unchanged_contract.stdout)

        retired = deepcopy(spec)
        retired["paths"][path].pop(extension)
        self.spec.write_text(json.dumps(retired))
        retirement = self.commit("Retire CONNECT")
        unlabeled = self.compare(base=registered, candidate=retirement)
        self.assertNotEqual(unlabeled.returncode, 0, unlabeled.stdout)
        self.assertIn(f"removed CONNECT {path}", unlabeled.stderr)
        labeled = self.compare(base=registered, candidate=retirement, labeled=True)
        self.assertEqual(labeled.returncode, 0, labeled.stderr)
        self.assertIn(f"removed CONNECT {path} allowed by the arch-exception label", labeled.stdout)

        for name, apply, expected in (
            ("removed response", lambda change: change["paths"][path][extension]["CONNECT"]["responses"].pop("204"), "changed CONNECT"),
            ("invalid response map", lambda change: change["paths"][path][extension]["CONNECT"].update(responses=[]), "nonempty responses"),
            ("external reference", lambda change: change["components"]["responses"]["Unavailable"].update({"$ref": "https://example.invalid/spec"}), "expected a local"),
            ("dangling reference", lambda change: change["components"]["responses"].pop("Unavailable"), "OpenAPI reference not found"),
            ("inherited server", lambda change: change["servers"][0].update(url="/api"), "changed CONNECT"),
            ("inherited parameter", lambda change: change["paths"][path]["parameters"][0].update(required=False), "changed CONNECT"),
            ("inherited security", lambda change: change.update(security=[]), "changed CONNECT"),
            ("referenced scheme", lambda change: change["components"]["securitySchemes"]["session"].update(name="other"), "changed CONNECT"),
            ("referenced response", lambda change: change["components"]["responses"]["Unavailable"].update(content={"text/plain": {"schema": {"type": "string"}}}), "changed CONNECT"),
            ("duplicate method", lambda change: change["paths"][path][extension].update(GET=operation), "must contain a CONNECT operation"),
            ("duplicate operation ID", lambda change: change["paths"][path][extension]["CONNECT"].update(operationId="proxyGet"), "unique operationId"),
            ("bare method", lambda change: change["paths"][path].update(connect=operation), "register CONNECT in"),
        ):
            with self.subTest(name=name):
                edited = deepcopy(spec)
                apply(edited)
                self.spec.write_text(json.dumps(edited))
                result = self.compare(base=registered, candidate=self.commit(name), labeled=True)
                self.assertNotEqual(result.returncode, 0, result.stdout)
                self.assertIn(expected, result.stderr)


if __name__ == "__main__":
    unittest.main()
