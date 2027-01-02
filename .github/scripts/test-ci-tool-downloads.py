#!/usr/bin/env python3
"""Offline download, cache, cleanup and exit-status checks for pinned CI tools."""

import io
import json
import os
from pathlib import Path
import subprocess
import tarfile
import tempfile
import unittest


SCRIPTS = Path(__file__).resolve().parent
TOOLS = {
    "actionlint.sh": ("actionlint", "actionlint-1.7.12", "w:gz"),
    "shellcheck-error.sh": (
        "shellcheck-v0.11.0/shellcheck",
        "shellcheck-0.11.0",
        "w:xz",
    ),
    "trivy-image.sh": ("trivy", "trivy-0.77.0", "w:gz"),
}
MOCK_CURL = """#!/usr/bin/env python3
import os
from pathlib import Path
import shutil
import sys
args = sys.argv[1:]
assert args[args.index('--connect-timeout') + 1] == '15'
assert args[args.index('--max-time') + 1] == '60'
assert any(arg.startswith('https://github.com/') for arg in args)
state = Path(os.environ['GRASP_CI_TOOL_TEST_ATTEMPTS'])
attempt = int(state.read_text()) + 1 if state.exists() else 1
state.write_text(str(attempt))
output = Path(args[args.index('-o') + 1])
if attempt <= int(os.environ['GRASP_CI_TOOL_TEST_FAILURES']):
    output.write_bytes(b'incomplete HTTP 503 download')
    sys.exit(22)
if os.environ['GRASP_CI_TOOL_TEST_CORRUPT'] == '1':
    output.write_bytes(b'not an archive')
else:
    shutil.copyfile(os.environ['GRASP_CI_TOOL_TEST_ARCHIVE'], output)
"""
MOCK_TOOL = b"""#!/usr/bin/env python3
import os
from pathlib import Path
import shutil
import sys
log = Path(os.environ['GRASP_CI_TOOL_TEST_RUNS'])
with log.open('a') as output:
    output.write('run\\n')
status = int(os.environ['GRASP_CI_TOOL_TEST_STATUS'])
if status:
    raise SystemExit(status)
if Path(sys.argv[0]).name.startswith('trivy-'):
    args = sys.argv[1:]
    target = os.environ['GRASP_CI_TOOL_TEST_SCAN_TARGET']
    assert args[0] == 'image'
    assert args[args.index('--image-src') + 1] == 'docker'
    assert args[args.index('--scanners') + 1] == 'vuln'
    assert args[args.index('--severity') + 1] == 'CRITICAL'
    assert args[args.index('--format') + 1] == 'json'
    assert Path(args[args.index('--ignorefile') + 1]).name == f'trivy-{target}-ignore.yaml'
    assert args[-1] == {'server': 'grasp-server:ci', 'sandbox': 'universal-sandbox:ci'}[target]
    assert '--show-suppressed' in args
    shutil.copyfile(os.environ['GRASP_CI_TOOL_TEST_SCAN_FIXTURE'], args[args.index('--output') + 1])
"""
MOCK_SHASUM = """#!/usr/bin/env python3
from pathlib import Path
import os
import sys
assert sys.argv[1:] == ['-a', '256', '--check']
digest, archive = sys.stdin.read().strip().split(maxsplit=1)
assert len(digest) == 64 and all(digit in '0123456789abcdef' for digit in digest)
assert Path(archive).is_file()
raise SystemExit(int(os.environ['GRASP_CI_TOOL_TEST_CHECKSUM_MISMATCH']))
"""


class CIToolDownloads(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory(prefix="grasp-ci-download-test-")
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)

    def fixture(self, tool, *, failures=0, corrupt=False, status=0):
        root = self.root / tool
        root.mkdir()
        commands = root / "bin"
        commands.mkdir()
        for name, source in (
            ("curl", MOCK_CURL),
            ("sleep", "#!/bin/sh\nexit 0\n"),
            ("shasum", MOCK_SHASUM),
        ):
            path = commands / name
            path.write_text(source)
            path.chmod(0o755)
        work = root / "work"
        work.mkdir()
        member, cached, mode = TOOLS[tool]
        archive = root / "archive"
        with tarfile.open(archive, mode) as output:
            info = tarfile.TarInfo(member)
            info.mode = 0o755
            info.size = len(MOCK_TOOL)
            output.addfile(info, io.BytesIO(MOCK_TOOL))
        scan_fixture = root / "trivy-fixture.json"
        scan_fixture.write_text('{"SchemaVersion": 2, "Results": []}')
        env = {
            **os.environ,
            "PATH": str(commands) + os.pathsep + os.environ["PATH"],
            "TMPDIR": str(work),
            "XDG_CACHE_HOME": str(root / "cache"),
            "GRASP_CI_TOOL_TEST_ATTEMPTS": str(root / "attempts"),
            "GRASP_CI_TOOL_TEST_ARCHIVE": str(archive),
            "GRASP_CI_TOOL_TEST_RUNS": str(root / "runs"),
            "GRASP_CI_TOOL_TEST_FAILURES": str(failures),
            "GRASP_CI_TOOL_TEST_CORRUPT": str(int(corrupt)),
            "GRASP_CI_TOOL_TEST_STATUS": str(status),
            "GRASP_CI_TOOL_TEST_CHECKSUM_MISMATCH": "0",
            "GRASP_CI_TOOL_TEST_SCAN_TARGET": "server",
            "GRASP_CI_TOOL_TEST_SCAN_FIXTURE": str(scan_fixture),
            "GRASP_CI_TOOL_TEST_SCAN_REPORT": str(root / "trivy-report.json"),
        }
        return env, root / "cache" / "grasp-ci" / cached

    def run_tool(self, tool, env):
        cmd = [str(SCRIPTS / tool)]
        if tool == "trivy-image.sh":
            cmd.extend([env["GRASP_CI_TOOL_TEST_SCAN_TARGET"], env["GRASP_CI_TOOL_TEST_SCAN_REPORT"]])
        result = subprocess.run(
            cmd,
            env=env,
            text=True,
            capture_output=True,
            timeout=10,
            check=False,
        )
        self.assertEqual(list(Path(env["TMPDIR"]).iterdir()), [], result.stderr)
        return result

    def test_transient_download_recovers_and_then_uses_cache(self):
        for tool in TOOLS:
            with self.subTest(tool=tool):
                env, cached = self.fixture(tool, failures=1)
                result = self.run_tool(tool, env)
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertTrue(cached.is_file())
                self.assertEqual(Path(env["GRASP_CI_TOOL_TEST_ATTEMPTS"]).read_text(), "2")
                self.assertEqual(Path(env["GRASP_CI_TOOL_TEST_RUNS"]).read_text(), "run\n")
                result = self.run_tool(tool, env)
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertEqual(Path(env["GRASP_CI_TOOL_TEST_ATTEMPTS"]).read_text(), "2")

    def test_exhausted_download_fails_without_cache_or_tool_execution(self):
        for tool in TOOLS:
            with self.subTest(tool=tool):
                env, cached = self.fixture(tool, failures=99)
                result = self.run_tool(tool, env)
                self.assertEqual(result.returncode, 22, result.stderr)
                self.assertEqual(Path(env["GRASP_CI_TOOL_TEST_ATTEMPTS"]).read_text(), "3")
                self.assertFalse(cached.exists())
                self.assertFalse(Path(env["GRASP_CI_TOOL_TEST_RUNS"]).exists())

    def test_invalid_archive_is_not_cached_or_retried_as_transport(self):
        for tool in TOOLS:
            with self.subTest(tool=tool):
                env, cached = self.fixture(tool, corrupt=True)
                result = self.run_tool(tool, env)
                self.assertNotEqual(result.returncode, 0, result.stderr)
                self.assertEqual(Path(env["GRASP_CI_TOOL_TEST_ATTEMPTS"]).read_text(), "1")
                self.assertFalse(cached.exists())
                self.assertFalse(Path(env["GRASP_CI_TOOL_TEST_RUNS"]).exists())

    def test_tool_failure_is_preserved_and_never_retried(self):
        for tool in TOOLS:
            with self.subTest(tool=tool):
                env, cached = self.fixture(tool, status=42)
                result = self.run_tool(tool, env)
                self.assertEqual(result.returncode, 42, result.stderr)
                self.assertTrue(cached.is_file())
                self.assertEqual(Path(env["GRASP_CI_TOOL_TEST_ATTEMPTS"]).read_text(), "1")
                self.assertEqual(Path(env["GRASP_CI_TOOL_TEST_RUNS"]).read_text(), "run\n")

    def test_postgres_retries_only_the_missing_image_download(self):
        docker = self.root / "docker"
        docker.write_text("""#!/bin/sh
echo "$1" >> calls
case "$1" in
  image) test -f cached ;;
  pull) if test -f attempted; then touch cached; else touch attempted; exit 1; fi ;;
  run) test -f cached && echo test-container ;;
  port) echo 127.0.0.1:5432 ;;
  exec|rm) exit 0 ;;
  *) exit 2 ;;
esac
""")
        docker.chmod(0o755)
        env = {**os.environ, "TEST_POSTGRES_DSN": "", "PATH": str(self.root) + os.pathsep + os.environ["PATH"]}
        wrapper = SCRIPTS.parents[1] / "scripts/with-test-postgres.sh"
        for pulls in (2, 0):
            result = subprocess.run(
                [wrapper, "sh", "-c", "echo test >> calls; exit 42"],
                cwd=self.root, env=env, text=True, capture_output=True, timeout=10,
            )
            self.assertEqual(result.returncode, 42, result.stderr)
            calls = self.root / "calls"
            self.assertEqual(calls.read_text().splitlines(),
                             ["image"] + ["pull"] * pulls + ["run", "port", "exec", "test", "rm"])
            calls.unlink()

    def test_trivy_rejects_a_checksum_mismatch_before_install(self):
        tool = "trivy-image.sh"
        env, cached = self.fixture(tool)
        env["GRASP_CI_TOOL_TEST_CHECKSUM_MISMATCH"] = "1"
        result = self.run_tool(tool, env)
        self.assertNotEqual(result.returncode, 0)
        self.assertFalse(cached.exists())
        self.assertFalse(Path(env["GRASP_CI_TOOL_TEST_RUNS"]).exists())

    def test_trivy_gate_requires_a_fixed_critical_finding(self):
        tool = "trivy-image.sh"
        env, _ = self.fixture(tool)
        env["GRASP_CI_TOOL_TEST_SCAN_TARGET"] = "sandbox"
        fixture = Path(env["GRASP_CI_TOOL_TEST_SCAN_FIXTURE"])
        report = Path(env["GRASP_CI_TOOL_TEST_SCAN_REPORT"])
        findings = [{"Severity": "CRITICAL", "FixedVersion": ""}, {"Severity": "HIGH", "FixedVersion": "1.2.3"}]
        scan = {"SchemaVersion": 2, "Results": [{"Vulnerabilities": findings}]}
        fixture.write_text(json.dumps(scan))
        result = self.run_tool(tool, env)
        self.assertEqual(result.returncode, 0, result.stderr)

        findings.append({"Severity": "CRITICAL", "FixedVersion": "1.2.3"})
        fixture.write_text(json.dumps(scan))
        result = self.run_tool(tool, env)
        self.assertEqual(result.returncode, 1, result.stderr)
        self.assertIn("1 CRITICAL findings with available fixes", result.stdout)
        self.assertEqual(json.loads(report.read_text()), scan)

    def test_trivy_rejects_an_invalid_report(self):
        tool = "trivy-image.sh"
        env, _ = self.fixture(tool)
        Path(env["GRASP_CI_TOOL_TEST_SCAN_FIXTURE"]).write_text("{}")
        result = self.run_tool(tool, env)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("invalid Trivy report", result.stderr)


if __name__ == "__main__":
    unittest.main()
