"""Local E2B API and envd subset for the native pause drill.

A disposable Docker guest runs the checkout's bootstrap and Runner. Freezing
the container tests the control protocol, not Firecracker snapshot durability.
"""

from email.parser import BytesParser
from email.policy import default
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
from pathlib import Path
import secrets
import struct
import subprocess
import tempfile
from threading import Thread
from urllib.parse import parse_qs, urlsplit


def docker(*args):
    return subprocess.run(["docker", *args], check=True, capture_output=True,
                          timeout=60).stdout.decode().strip()


def serve(stack, handler):
    server = ThreadingHTTPServer(("127.0.0.1", 0), handler)
    stack.callback(server.server_close)
    stack.callback(server.shutdown)
    Thread(target=server.serve_forever, daemon=True).start()
    return f"http://127.0.0.1:{server.server_port}"


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass  # Never record presigned URLs or headers.

    def reply(self, value, status=200, content_type=None):
        self.send_response(status)
        if content_type:
            self.send_header("Content-Type", content_type)
        if value is not None:
            if isinstance(value, bytes):
                body = value
            else:
                self.send_header("Content-Type", "application/json")
                body = json.dumps(value).encode()
            self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        if value is not None:
            self.wfile.write(body)

    def do_GET(self):
        self.route(urlsplit(self.path).path, self.rfile.read(int(self.headers.get("Content-Length", 0))))

    do_POST = do_DELETE = do_GET


def fixture(stack, image, key):
    network = docker("network", "create", "--internal", "grasp-e2b-" + secrets.token_hex(6))
    stack.callback(docker, "network", "rm", network)
    address = docker("network", "inspect", network, "--format", "{{(index .IPAM.Config 0).Gateway}}")
    guest = {}
    profile = dict(templateID="local-fixture", cpuCores=2, memoryMB=1024, diskGi=1)
    root = "/run/grasp-e2b/"
    # Expose only the bootstrap directory to the envd double. Per-probe
    # docker exec would also need a live guest just to inspect readiness.
    files = Path(stack.enter_context(tempfile.TemporaryDirectory(prefix="grasp-envd-")))

    def remove():
        if guest:
            docker("rm", "-fv", guest["sandboxID"])
            guest.clear()

    stack.callback(remove)

    class Control(Handler):
        def route(self, path, body):
            if self.headers.get("X-API-Key") != key:
                return self.reply(None, 403)
            if path == "/v2/sandboxes":
                query = parse_qs(urlsplit(self.path).query)
                expected = parse_qs(query["metadata"][0])
                if not guest or any([guest["metadata"].get(k)] != v for k, v in expected.items()):
                    return self.reply([])
                return self.reply([guest])
            if path == "/sandboxes" and self.command == "POST":
                launch = json.loads(body)
                if guest or not launch["secure"] or launch["network"]["allowPublicTraffic"] is not False:
                    return self.reply(None, 409)
                node = docker("run", "-d", "--pull=never", "--network", network, "-v", f"{files}:{root}",
                              "--entrypoint", "sleep",
                              image, "infinity")
                guest.update(sandboxID=node, metadata=launch["metadata"], templateID=launch["templateID"],
                             cpuCount=profile["cpuCores"], memoryMB=profile["memoryMB"], state="running",
                             envdVersion="0.4.6", envdAccessToken=secrets.token_hex(), trafficAccessToken=secrets.token_hex())
                return self.reply(guest, 201)
            node = guest.get("sandboxID")
            base = f"/sandboxes/{node}"
            if not node:
                return self.reply(None, 404)
            if path == base and self.command == "DELETE":
                remove()
                return self.reply(None, 204)
            if path == base and self.command == "GET":
                return self.reply({k: v for k, v in guest.items() if not k.endswith("Token")})
            if path == base + "/pause":
                if json.loads(body) != {"memory": True, "requireHealthyGuest": True}:
                    return self.reply(None, 400)
                docker("pause", node)
                guest["state"] = "paused"
                return self.reply(None, 204)
            if path == base + "/connect":
                if json.loads(body)["memory"] is not True:
                    return self.reply(None, 400)
                if guest["state"] == "paused":
                    docker("unpause", node)
                guest.update(state="running", envdAccessToken=secrets.token_hex(), trafficAccessToken=secrets.token_hex())
                return self.reply(guest)
            if path == base + "/timeout":
                return self.reply(None, 204)
            return self.reply(None, 404)

    class Private(Handler):
        def route(self, path, body):
            node = guest.get("sandboxID")
            if (not node or guest["state"] != "running" or "X-API-Key" in self.headers
                    or self.headers.get("E2b-Sandbox-Id") != node or self.headers.get("E2b-Sandbox-Port") != "49983"
                    or self.headers.get("X-Access-Token") != guest["envdAccessToken"]
                    or self.headers.get("E2b-Traffic-Access-Token") != guest["trafficAccessToken"]):
                return self.reply(None, 403)
            if path == "/files":
                file = parse_qs(urlsplit(self.path).query)["path"][0]
                if file not in {root + name for name in ("runner", "env.sh", "bootstrap.sh", "capacity", "bootstrap.log")}:
                    return self.reply(None, 404)
                target = files / Path(file).name
                if self.command == "POST":
                    header = f"Content-Type: {self.headers['Content-Type']}\r\n\r\n".encode()
                    part = next(BytesParser(policy=default).parsebytes(header + body).iter_parts())
                    with os.fdopen(os.open(target, os.O_WRONLY | os.O_CREAT | os.O_TRUNC | os.O_NOFOLLOW, 0o600), "wb") as f:
                        f.write(part.get_payload(decode=True))
                    return self.reply([{"path": file, "type": "file"}])
                try:
                    with os.fdopen(os.open(target, os.O_RDONLY | os.O_NOFOLLOW), "rb") as f:
                        return self.reply(f.read())
                except FileNotFoundError:
                    return self.reply(None, 404)
            if path == "/process.Process/Start":
                proc = json.loads(body[5:])["process"]
                docker("exec", "-d", node, proc["cmd"], *proc["args"])
                event = b'{"event":{"start":{"pid":1}}}'
                return self.reply(struct.pack(">BI", 0, len(event)) + event, content_type="application/connect+json")
            self.reply(None, 404)

    return address, serve(stack, Control), serve(stack, Private), profile
