"""Offline acceptance checks. No SDK, Docker, cloud key or live guest required."""

import hashlib
import json
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import Mock, patch

from e2b_drill import Changes, standard_profile, wake_pending, workspace_command, workspace_result


SOURCE = Path(__file__).resolve().parents[1] / "sandbox-gateway/sandbox"
MARKER = "da" * 32
DIGEST = hashlib.sha256(MARKER.encode()).hexdigest()


class StandardTest(unittest.TestCase):
    def setUp(self):
        self.profile = dict(templateID="standard-id", cpuCores=2, memoryMB=3072, diskGi=20)
        self.report = dict(status="passed", stage="complete", probeCleanup="deleted", name="standard",
                           templateID="standard-id", buildID="build-1", desktop=False,
                           image="example.test/sandbox@sha256:" + "b" * 64,
                           imageLevel=int((SOURCE / "IMAGE_LEVEL").read_text()),
                           bootstrapSHA256=hashlib.sha256((SOURCE / "scripts/grasp-bootstrap.sh").read_bytes()).hexdigest(),
                           cpuCount=2, memoryMB=3072, minimumInitialWorkspaceGiB=20,
                           workspaceAvailableBytes=23205400576, gatewayTemplates={"standard": self.profile})

    def test_standard_cannot_lower_its_own_minimum(self):
        self.assertEqual(standard_profile(self.report, SOURCE), self.profile)
        for disk, measured in ((20, (20 << 30) - 1), (1, 19 << 30), (21, 20 << 30)):
            with self.subTest(disk=disk), self.assertRaises(RuntimeError):
                self.profile["diskGi"] = disk
                standard_profile(self.report | dict(minimumInitialWorkspaceGiB=disk,
                                                    workspaceAvailableBytes=measured), SOURCE)

    def test_report_identity_and_resources(self):
        for change in (dict(status="validated"), dict(probeCleanup="failed"), dict(desktop=True),
                       dict(bootstrapSHA256="old"), dict(imageLevel=0), dict(templateID="other"),
                       dict(memoryMB=1024), dict(cpuCount=1), dict(image="example.test/sandbox:latest")):
            with self.subTest(change=change), self.assertRaises(RuntimeError):
                standard_profile(self.report | change, SOURCE)


class WorkspaceTest(unittest.TestCase):
    def test_precreated_workspace_and_read_only_restore(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            file = root / ".grasp-e2b-drill"

            def run(write):
                cmd = workspace_command(MARKER, write).replace("/root/workspace", tmp)
                return subprocess.run(["bash", "-c", cmd], capture_output=True)

            root.chmod(0o755)
            initial = run(True)
            self.assertEqual(initial.returncode, 0)
            self.assertEqual(root.stat().st_mode & 0o7777, 0o700)
            self.assertEqual(file.read_text(), MARKER)
            self.assertIn(DIGEST.encode(), initial.stdout)
            self.assertEqual(run(False).stdout, initial.stdout)
            # A changed directory and file must remain changed after the read.
            root.chmod(0o755)
            file.write_text("changed")
            restored = run(False)
            self.assertEqual(root.stat().st_mode & 0o7777, 0o755)
            self.assertEqual(file.read_text(), "changed")
            with self.assertRaisesRegex(RuntimeError, "expected 700:0:0, got 755"):
                workspace_result(restored.stdout, MARKER, "restore")
            self.assertNotEqual(run(True).returncode, 0)
            self.assertEqual(file.read_text(), "changed")

    def test_pty_echo_partial_output_and_diagnostics(self):
        echo = workspace_command(MARKER, True).encode()
        self.assertFalse(workspace_result(echo, MARKER, "initial"))
        valid = f"\r\nGRASP-CHECK 700:0:0 {DIGEST}\r\n".encode()
        self.assertFalse(workspace_result(valid[:-1], MARKER, "restore"))
        self.assertTrue(workspace_result(echo + valid, MARKER, "restore"))
        for old, new, error in [(b"700:0:0", b"755:0:0", "755:0:0"), (b"700:0:0", b"700:1:0", "700:1:0"),
                                (b"700:0:0", b"700:0:1", "700:0:1"), (DIGEST.encode(), b"", "missing"),
                                (DIGEST.encode(), b"0"*64, "SHA-256")]:
            with self.subTest(new=new), self.assertRaisesRegex(RuntimeError, error):
                workspace_result(valid.replace(old, new), MARKER, "restore")
        with self.assertRaisesRegex(RuntimeError, "exclusive"):
            workspace_result(b"\nGRASP-CHECK failed\r\n", MARKER, "initial")


class ChangesTest(unittest.TestCase):
    def setUp(self):
        self.body = json.dumps(dict(templateID="t", secure=True, network=dict(allowPublicTraffic=False),
                                    metadata={"grasp.gateway.owner": "owner", "grasp.gateway.id": "allocation",
                                              "grasp.gateway.driver": "e2b"}))

    def start(self):
        changes = Changes("t")
        changes.owner = "owner"
        changes.authorize("POST", "/sandboxes", self.body)
        changes.created(dict(sandboxID="guest", templateID="t"))
        return changes

    def test_full_sequence_including_renewal_and_cleanup(self):
        for case in ("auto", "wake", "connect"):
            with self.subTest(case=case):
                changes = self.start()
                for action in ["timeout", "pause", "connect"] + (["connect"] if case == "connect" else []):
                    changes.authorize("POST", "/sandboxes/guest/" + action, b"")
                self.assertEqual(changes.check(case), 1)
                changes.authorize("DELETE", "/sandboxes/guest", b"")
                changes.check(case, cleaned=True)

    def test_block_before_forward_and_surface_thread_failure(self):
        for method, path in [("POST", "/sandboxes"), ("POST", "/sandboxes/guest/snapshots"),
                             ("POST", "/sandboxes/other/pause"), ("POST", "/sandboxes/other/connect"),
                             ("POST", "/sandboxes/other/timeout"), ("DELETE", "/sandboxes/other"),
                             ("DELETE", "/templates/t"), ("PATCH", "/sandboxes/guest"),
                             ("POST", "/sandboxes/guest/connect?x=1")]:
            with self.subTest(method=method, path=path):
                changes = self.start()
                with self.assertRaises(RuntimeError):
                    changes.authorize(method, path, self.body)
                self.assertEqual(changes.calls, ["create"])
                # The main test must still fail even if later calls look perfect.
                for action in ("pause", "connect"):
                    changes.authorize("POST", "/sandboxes/guest/" + action, b"")
                with self.assertRaisesRegex(RuntimeError, "second creation|out-of-scope"):
                    changes.check("auto")

    def test_wrong_template_or_duplicate_connect(self):
        changes = Changes("another")
        changes.owner = "owner"
        with self.assertRaisesRegex(RuntimeError, "template"):
            changes.authorize("POST", "/sandboxes", self.body)
        changes = self.start()
        for action in ("pause", "connect", "connect"):
            changes.authorize("POST", "/sandboxes/guest/" + action, b"")
        with self.assertRaisesRegex(RuntimeError, "unexpected provider calls"):
            changes.check("wake")


class WakeTest(unittest.TestCase):
    @patch("e2b_drill.select.select", return_value=([True], [], []))
    @patch("e2b_drill.subprocess.Popen")
    @patch("e2b_drill.HTTPConnection")
    def test_only_send_during_unclaimed_release(self, http, popen, _ready):
        tx = popen.return_value.__enter__.return_value
        tx.returncode = 0
        request = Mock(url="http://127.0.0.1:9000/api/sandboxes/7/wake")
        conn = http.return_value
        conn.getresponse.return_value.status = 200
        for state in ("stopped|snapshot||t", "saving|snapshot|releasing|f", ""):
            tx.stdout.readline.return_value = state
            with self.assertRaisesRegex(RuntimeError, "missed unclaimed"):
                wake_pending(Mock(), 7, request)
            conn.request.assert_not_called()
        tx.stdout.readline.return_value = "saving|snapshot|releasing|t"
        events = []
        conn.request.side_effect = lambda *args: events.append("send")
        tx.stdin.close.side_effect = lambda: events.append("unlock")
        conn.getresponse.side_effect = lambda: events.append("reply") or Mock(status=200)
        wake_pending(Mock(), 7, request)
        self.assertIn("WHERE id = 7 FOR SHARE NOWAIT", tx.stdin.write.call_args.args[0])
        self.assertEqual(events, ["send", "unlock", "reply"])
        conn.request.side_effect = OSError("send failed")
        with self.assertRaisesRegex(OSError, "send failed"):
            wake_pending(Mock(), 7, request)
        self.assertEqual(events[-1], "unlock")


if __name__ == "__main__":
    unittest.main()
