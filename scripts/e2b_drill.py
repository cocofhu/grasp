"""Acceptance checks for the disposable E2B recovery drill. No provider SDK."""

from contextlib import contextmanager
import hashlib
from http.client import HTTPConnection
import json
import re
import select
import subprocess
from threading import Lock
from urllib.parse import urlsplit


def require(ok, message):
    if not ok:
        raise RuntimeError(message)


def standard_profile(report, source):
    require(report["status"] == "passed" and report["stage"] == "complete"
            and report["probeCleanup"] == "deleted", "template probe incomplete")
    profile = report["gatewayTemplates"]["standard"]
    require(report["name"] == "standard" and report["desktop"] is False
            and report["templateID"] == profile["templateID"]
            and re.fullmatch(r"[A-Za-z0-9_-]{1,128}", report["templateID"])
            and re.fullmatch(r"[A-Za-z0-9_-]{1,128}", report["buildID"])
            and re.fullmatch(r"[a-z0-9][a-z0-9._:/-]*@sha256:[0-9a-f]{64}", report["image"])
            and report["imageLevel"] == int((source / "IMAGE_LEVEL").read_text())
            and report["bootstrapSHA256"] == hashlib.sha256((source / "scripts/grasp-bootstrap.sh").read_bytes()).hexdigest(),
            "expected standard template prepared from this checkout")
    require(profile["cpuCores"] == report["cpuCount"] == 2
            and profile["memoryMB"] == report["memoryMB"] == 3072,
            "standard requires 2 CPUs and 3072 MiB")
    disk = profile["diskGi"]
    require(type(disk) is int and disk == report["minimumInitialWorkspaceGiB"] and disk >= 20,
            "standard requires at least 20 GiB in both template and probe")
    require(type(report["workspaceAvailableBytes"]) is int and report["workspaceAvailableBytes"] >= disk << 30,
            "insufficient measured capacity")
    return profile


def workspace_command(marker, write):
    # The template may already contain a 0755 workspace. Prepare only this
    # disposable guest, before the first write. Never repair a restored guest.
    workspace = "/root/workspace"
    file = workspace + "/.grasp-e2b-drill"
    require(re.fullmatch("[0-9a-f]{64}", marker), "invalid drill marker")
    setup = ""
    if write:
        setup = (f"umask 077; set -C; chmod 700 {workspace} && printf %s {marker} >{file} "
                 "|| { printf '\\n%s%s failed\\n' GRASP- CHECK; exit 1; }; ")
    # Splitting the sentinel prevents PTY input echo from satisfying the check.
    return (setup + "printf '\\n%s%s %s %s\\n' GRASP- CHECK "
            f'"$(stat -c %a:%u:%g {workspace} || echo missing)" '
            f'"$(sha256sum {file} | cut -d\' \' -f1)"')


def workspace_result(data, marker, phase):
    match = re.search(rb"(?:^|\n)GRASP-CHECK ([^\r\n]*)\r*\n", data)
    if not match:
        return False
    mode, _, digest = match[1].partition(b" ")
    require(mode != b"failed", f"{phase}: chmod or exclusive marker write failed")
    require(re.fullmatch(rb"[0-7]+:[0-9]+:[0-9]+", mode), f"{phase}: workspace stat failed")
    require(mode == b"700:0:0", f"{phase}: workspace expected 700:0:0, got {mode.decode()}")
    require(digest == hashlib.sha256(marker.encode()).hexdigest().encode(),
            f"{phase}: marker missing or SHA-256 mismatch")
    return True


class Changes:
    """Only forward writes to the guest returned by our single private create."""

    def __init__(self, template):
        self.template = template
        self.owner = self.allocation = self.guest = None
        self.lock = Lock()
        self.failure = None
        self.calls = []

    def authorize(self, method, path, body):
        # ThreadingHTTPServer exceptions do not propagate to the test thread.
        with self.lock:
            try:
                action = self._action(method, path, body)
            except (ValueError, TypeError, KeyError, RuntimeError) as exc:
                self.failure = str(exc) if isinstance(exc, RuntimeError) else "invalid provider request"
                raise RuntimeError(self.failure) from None
            self.calls.append(action)
            return action

    def _action(self, method, path, body):
        if method == "POST" and path == "/sandboxes":
            launch = json.loads(body)
            labels = launch["metadata"]
            require(self.owner and labels["grasp.gateway.owner"] == self.owner
                    and labels["grasp.gateway.driver"] == "e2b" and launch["secure"] is True
                    and launch["network"]["allowPublicTraffic"] is False
                    and launch["templateID"] == self.template,
                    "unexpected owner, template or non-private creation")
            require(self.allocation is None, "unexpected second creation")
            allocation = labels["grasp.gateway.id"]
            require(re.fullmatch("[A-Za-z0-9_-]{1,128}", allocation), "invalid allocation ID")
            self.allocation = allocation
            return "create"
        require(self.guest, "mutation before a confirmed create")
        base = "/sandboxes/" + self.guest
        if method == "DELETE" and path == base:
            return "delete"
        if method == "POST":
            for action in ("pause", "connect", "timeout"):
                if path == base + "/" + action:
                    return action
        raise RuntimeError("out-of-scope provider mutation")

    def created(self, response):
        with self.lock:
            guest = response.get("sandboxID")
            require(isinstance(guest, str) and re.fullmatch("[A-Za-z0-9_-]{1,128}", guest),
                    "invalid provider guest ID")
            require(self.guest is None, "unexpected second guest")
            self.guest = guest
            if response.get("templateID") != self.template:
                self.failure = "provider created a different template"

    def check(self, case, cleaned=False):
        with self.lock:
            require(not self.failure, self.failure)
            expected = ["create", "pause", "connect"]
            if case == "connect":
                expected.append("connect")
            if cleaned:
                expected.append("delete")
            lifecycle = [action for action in self.calls if action != "timeout"]
            require(lifecycle == expected, f"unexpected provider calls: {lifecycle}, expected {expected}")
            return self.calls.count("timeout")


@contextmanager
def pending_release(postgres, server_id):
    """Keep the unclaimed release stable just until the HTTP request is sent."""
    require(type(server_id) is int and server_id > 0, "invalid Server sandbox ID")
    # A separate psql transaction in this drill's disposable Server DB only.
    # NOWAIT rejects an overlapping writer. Never hold the row for the reply.
    query = f"""BEGIN;
SET LOCAL idle_in_transaction_session_timeout = '20s';
SELECT status, recovery_kind, recovery_phase, coalesce(workspace_leases::jsonb->>'writer','') = ''
FROM sandboxes WHERE id = {server_id} FOR SHARE NOWAIT;
"""
    with subprocess.Popen(["docker", "exec", "-i", postgres.node, "psql", "-XqAt", "-v", "ON_ERROR_STOP=1",
                           "-U", "grasp", "-d", "grasp"], text=True, stdin=subprocess.PIPE,
                          stdout=subprocess.PIPE) as lock:
        try:
            lock.stdin.write(query)
            lock.stdin.flush()
            require(select.select([lock.stdout], [], [], 20)[0], "timed out checking pending release")
            require(lock.stdout.readline().strip() == "saving|snapshot|releasing|t",
                    "wake missed unclaimed release; automatic confirmation may have won")
            yield
        finally:
            lock.stdin.close()
            # EOF rolls back the read transaction, including on send failure.
            lock.wait(timeout=25)
        require(lock.returncode == 0, "release observation failed")


def wake_pending(postgres, server_id, request):
    origin = urlsplit(request.url)
    conn = HTTPConnection(origin.hostname, origin.port, timeout=1200)
    try:
        conn.connect()
        with pending_release(postgres, server_id):
            conn.request("POST", request.path_url, request.body, request.headers)
        print("ok   wake sent while Server saving snapshot/releasing, no previous writer", flush=True)
        response = conn.getresponse()
        response.read()
        require(response.status == 200, f"wake HTTP {response.status}")
    finally:
        conn.close()
