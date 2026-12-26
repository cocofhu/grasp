"""Run the image entrypoint against a loopback-only synthetic pool."""
import hashlib
import http.server
import io
import json
import os
from pathlib import Path
import platform
import subprocess
import tarfile
import tempfile
import threading
import unittest

BOOT = Path(__file__).resolve().parents[1] / "sandbox/scripts/grasp-bootstrap.sh"


def sha(data):
    return hashlib.sha256(data).hexdigest()


def archive(files):
    buf = io.BytesIO()
    with tarfile.open(fileobj=buf, mode="w:gz") as tar:
        for name, data in files.items():
            header = tarfile.TarInfo(name)
            header.size = len(data)
            header.mode = 0o700 if name.endswith(".sh") else 0o600
            tar.addfile(header, io.BytesIO(data))
    return buf.getvalue()


def runtime():
    body = b'#!/bin/bash\nset -eu\n[[ ! -v SANDBOX_INJECT_HEADERS && ! -v GRASP_RUNTIME_URL ]]\necho new > "$MARKER"\n'
    body = b'#!/bin/bash\nset -eu\n[[ ! -v SANDBOX_INJECT_HEADERS && ! -v GRASP_RUNTIME_URL ]]\necho new > "$MARKER"\n'
    version = sha(f"{sha(body)}  ./scripts/startup.sh\n./scripts/startup.sh\n".encode())
    arch = {"aarch64": "arm64", "x86_64": "amd64"}[platform.machine()]
    return archive({"scripts/startup.sh": body,
                    "MANIFEST": f"version={version}\narch={arch}\nmin_image=4\n".encode()})


class Pool(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        self.server.visited.append((self.headers["Host"], self.path))
        status, data = self.server.responses.get(self.path, (404, b""))
        if self.headers.get("Authorization") != "Bearer local-test":
            status, data = 401, b""
        self.send_response(status)
        if status == 302:
            self.send_header("Location", "http://127.0.0.1:1/server")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def log_message(self, *args):
        pass


class Batch(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.pool = http.server.HTTPServer(("127.0.0.1", 0), Pool)
        cls.host = "%s:%d" % cls.pool.server_address
        threading.Thread(target=cls.pool.serve_forever, daemon=True).start()
        cls.addClassCleanup(cls.pool.server_close)
        cls.addClassCleanup(cls.pool.shutdown)

    def check(self, base, mode, failure):
        root, target = base / "runtime", base / "config"
        git = root / ".git-input"
        git.mkdir(parents=True)
        target.mkdir()
        (git / "config").write_text("old-A")
        (target / "config").write_text("old-B")
        (base / "level").write_text("4")
        current = root / "current"
        if mode == "cold":
            (root / "old").mkdir()
            (root / "old/program").write_text("old")
            current.symlink_to("old")
        config = archive({"config": b"B"})
        if failure == "bad-archive":
            config = b"not a tgz"
        if failure == "truncated":
            config = config[:-4]
        if failure == "unsafe":
            config = archive({"../escape": b"B"})
        responses, files = {}, []
        for role, data in [("git", archive({"config": b"A", "git/manifest.json": b"[]"})),
                           ("config", config), ("runtime", runtime())]:
            files.append(dict(role=role, size=len(data), sha256=sha(data)))
            if role == "config":
                files[-1]["destination"] = str(target)
            responses["/" + role + "/" + sha(data)] = {
                "404": (404, b""), "bad-bytes": (200, b"!" * len(data)), "redirect": (302, b""),
                "expired": (401, b"")
            }.get(failure, (200, data)) if role == "config" else (200, data)
        raw = json.dumps(dict(pool="pool", instance="i", generation="new", batch=sha(b"batch"), files=files)).encode()
        route = "/bootstrap/i/full/" + sha(raw)
        self.pool.responses = {route + key: val for key, val in responses.items()}
        self.pool.responses[route] = (200, raw.replace(b"new", b"old") if failure == "generation" else raw)
        self.pool.visited = []
        env = dict(PATH=os.environ["PATH"], GRASP_RUNTIME_ROOT=str(root), MARKER=str(base / "marker"),
                   GRASP_RUNNER_ID="other" if failure == "pool" else "pool",
                   GRASP_RUNTIME_INSTANCE="j" if failure == "instance" else "i",
                   GRASP_IMAGE_LEVEL_FILE=str(base / "level"), GRASP_BOOTSTRAP_ATTEMPTS="1",
                   GRASP_RUNTIME_URL="http://" + self.host + route,
                   SANDBOX_INJECT_HEADERS="Authorization: Bearer local-test",
                   HTTP_PROXY="http://127.0.0.1:1")
        if failure == "allocation":
            env.update(GRASP_BOOT_ALLOCATION=sha(b"previous"), GRASP_RUNTIME_KEY="current")
        result = subprocess.run(["bash", BOOT, "fetch"], env=env, capture_output=True, timeout=10)
        self.assertEqual(result.returncode, int(bool(failure)), result.stderr)
        self.assertNotIn(b"local-test", result.stderr)
        self.assertTrue(all(h == self.host and p.startswith(route) for h, p in self.pool.visited))
        if failure in ("404", "bad-bytes", "expired", "redirect"):
            self.assertEqual(len(self.pool.visited), 3)
        self.assertEqual((git / "config").read_text(), "old-A" if failure else "A")
        self.assertEqual((target / "config").read_text(), "old-B" if failure else "B")
        self.assertEqual((base / "marker").exists(), not failure)
        if failure and mode == "cold":
            self.assertEqual(os.readlink(current), "old")
            self.assertEqual((current / "program").read_text(), "old")
        elif failure:
            self.assertFalse(current.is_symlink())
        else:
            self.assertTrue((current / "MANIFEST").is_file())
            print(mode, self.host, [p.split("/")[5] if p.count("/") > 4 else "manifest" for _, p in self.pool.visited])

    def test_boot(self):
        for mode in ("first", "cold"):
            for failure in ("", "404", "bad-bytes", "bad-archive", "truncated", "unsafe", "allocation", "expired", "generation", "pool", "instance", "redirect"):
                with self.subTest(mode=mode, failure=failure), tempfile.TemporaryDirectory() as d:
                    self.check(Path(d), mode, failure)


if __name__ == "__main__":
    unittest.main()
