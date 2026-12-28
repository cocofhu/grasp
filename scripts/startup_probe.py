"""Verify the built Grasp, Gateway and guest across the real pool boundary."""
from contextlib import contextmanager
import hashlib
from http.client import HTTPConnection
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
from pathlib import Path
import re
import secrets
import subprocess
import tarfile
import time
import uuid
from threading import Thread
from urllib.request import Request, urlopen

from backend_probe import ROOT, SAFE_ENV, free_port


LEGACY = {"GRASP_RUNNER_SERVERS", "GRASP_RUNTIME_SERVERS", "GRASP_SANDBOX_RUNNERS",
          "GRASP_LINK_TLS_ADDR", "GRASP_LINK_TLS_DIR", "GRASP_GATEWAY_ADDR", "GRASP_SANDBOX_GATEWAYS",
          "GRASP_RUNNER_ID", "GRASP_RUNNER_SECRET", "GRASP_RUNNER_CA_FILE",
          "GRASP_RUNTIME_CA", "GRASP_RUNTIME_KEY", "GRASP_RUNTIME_INSTANCE"}
OLD_PATHS = ("/sandbox-inject/", "/_grasp/runtime", "/_grasp/runner")


def docker(*args):
    return subprocess.check_output(["docker", *args], env=SAFE_ENV, text=True,
                                   stderr=subprocess.STDOUT, timeout=45).strip()


def sha(data):
    return hashlib.sha256(data).hexdigest()


def check_build(product, build, revision):
    profile = json.loads((product / "profile.json").read_text())
    if sha((product / "grasp").read_bytes()) != profile["Files"]["grasp"]:
        raise RuntimeError("Server differs from the selected product")
    runtime = build / "sandbox-runtime.tgz"
    if not runtime.is_file():
        raise RuntimeError("sandbox runtime bundle missing")
    image = (build / "image.id").read_text().strip()
    metadata = json.loads(docker("image", "inspect", image))[0]
    labels = metadata["Config"]["Labels"]
    if (metadata["Id"] != image or labels["org.opencontainers.image.revision"] != revision
            or labels["grasp.test.server"] != profile["Files"]["grasp"]
            or labels["grasp.test.gateway"] != sha((build / "gateway").read_bytes())
            or labels["grasp.test.runtime"] != sha(runtime.read_bytes())):
        raise RuntimeError("mixed Server, Gateway, runtime or sandbox builds")
    with tarfile.open(runtime) as archive:
        manifest = dict(line.split("=", 1) for line in archive.extractfile("./MANIFEST").read().decode().splitlines())
    level = (ROOT / "sandbox-gateway/sandbox/IMAGE_LEVEL").read_text().strip()
    if manifest["min_image"] != level or not re.fullmatch("[0-9a-f]{64}", manifest["version"]):
        raise RuntimeError("invalid runtime manifest or image level")
    print(f"build {revision} server={labels['grasp.test.server'][:12]} gateway={labels['grasp.test.gateway'][:12]} image={image[:19]} "
          f"level={level} runtime={manifest['version'][:12]}", flush=True)
    return image, manifest


def check_process(child, command):
    proc = Path("/proc") / str(child.pid)
    argv = (proc / "cmdline").read_bytes().decode().strip("\0").split("\0")
    if not (proc / "exe").samefile(command[0]) or argv != list(map(str, command)):
        raise RuntimeError("unexpected running binary or command")


def require_rejection(command, env, marker, work):
    result = subprocess.run(command, env=env, cwd=work, stdout=subprocess.PIPE,
                            stderr=subprocess.STDOUT, text=True, timeout=30)
    if result.returncode <= 0 or marker not in result.stdout:
        raise RuntimeError(f"expected startup to reject legacy settings ({marker})")


def check_legacy(server, config, gateway, image, postgres, work):
    settings = json.loads(config.read_text())
    del settings["sandbox"]["pools"]
    legacy = work / "old.json"
    legacy.write_text(json.dumps(settings))
    old = "wss://127.0.0.1:1"
    runners = json.dumps([{"id": "old", "secret": secrets.token_hex(32)}])
    require_rejection([server, legacy], dict(SAFE_ENV, GRASP_SANDBOX_RUNNERS=runners,
                      GRASP_RUNNER_SERVERS=old), "GRASP_SANDBOX_RUNNERS has been removed", work)
    require_rejection([gateway], dict(SAFE_ENV, **postgres.gateway, SBGW_API_KEYS=secrets.token_hex(32),
                      GRASP_RUNNER_SERVERS=old), "SBGW_CONTROL_ADDR requires", work)
    require_rejection(["docker", "run", "--rm", "--network", "none", "--pull", "never",
                       "-e", "GRASP_RUNTIME_SERVERS=" + old, "-e", "GRASP_RUNNER_SERVERS=" + old,
                       "--entrypoint", "sh", image, "-ec",
                       'test -z "$(ls -A /opt/grasp-runtime)$(ls -A /root/workspace)$(ls -A /root/source)"; exec /grasp-bootstrap.sh fetch'],
                      SAFE_ENV, "GRASP_RUNTIME_URL", work)
    print("ok   legacy-only Server, Gateway and empty-volume bootstrap rejected", flush=True)


@contextmanager
def observe_delivery(pool):
    """Forward the advertised bootstrap endpoint solely to this Gateway. Never log tickets."""
    host, port = pool["SBGW_BOOTSTRAP_ADDR"].rsplit(":", 1)
    upstream = free_port()
    pool["SBGW_BOOTSTRAP_ADDR"] = f"127.0.0.1:{upstream}"
    requests = []

    class Forward(BaseHTTPRequestHandler):
        def log_message(self, *args):
            pass

        def do_GET(self):
            conn = HTTPConnection("127.0.0.1", upstream, timeout=60)
            try:
                conn.request("GET", self.path, headers={"Authorization": self.headers.get("Authorization", "")})
                response = conn.getresponse()
                data = response.read()
                requests.append((self.path, response.status, sha(data)))
                self.send_response(response.status)
                self.send_header("Content-Length", str(len(data)))
                self.end_headers()
                self.wfile.write(data)
            finally:
                conn.close()

    with ThreadingHTTPServer((host, int(port)), Forward) as tap:
        thread = Thread(target=tap.serve_forever, daemon=True)
        thread.start()
        try:
            yield requests
        finally:
            tap.shutdown()
            thread.join()


def check_delivery(env, pool, requests, digest):
    instance = env["GRASP_RUNNER_INSTANCE"]
    origin = pool["SBGW_BOOTSTRAP_URL"]
    path = env["GRASP_RUNTIME_URL"].removeprefix(origin)
    if (not env["GRASP_RUNTIME_URL"].startswith(origin + "/")
            or not re.fullmatch(rf"/bootstrap/{re.escape(instance)}/full/[0-9a-f]{{64}}", path)
            or env["GRASP_RUNNER_GATEWAY"] != pool["SBGW_RUNNER_URL"]
            or env["GRASP_RUNNER_POOL"] != pool["SBGW_POOL_ID"] or LEGACY.intersection(env)):
        raise RuntimeError("guest is not bound exclusively to the test pool")
    if any(old in route for old in OLD_PATHS for route, _, _ in requests):
        raise RuntimeError("legacy bootstrap route detected")
    if ((path, 200, path.rsplit("/", 1)[1]) not in requests
            or (path + "/runtime/" + digest, 200, digest) not in requests
            or not any(p == path + "/git/" + h and code == 200 for p, code, h in requests)):
        raise RuntimeError("Gateway did not deliver the expected full batch")


def check_guest(pool, build, manifest, requests):
    ids = docker("ps", "-q", "--filter", "label=grasp.gateway.id=" + pool["SBGW_POOL_ID"]).split()
    if len(ids) != 1:
        raise RuntimeError("expected one running guest in the private test pool")
    guest = ids[0]
    info = json.loads(docker("inspect", guest))[0]
    volumes = {m["Destination"] for m in info["Mounts"] if m["Type"] == "volume"}
    if (info["Image"] != pool["SBGW_DOCKER_IMAGE"] or [info["Path"], *info["Args"]] != ["/grasp-bootstrap.sh", "fetch"]
            or volumes != {"/opt/grasp-runtime", "/root/workspace", "/root/source"}):
        raise RuntimeError("unexpected guest image, entrypoint or volumes")
    env = dict(item.split("=", 1) for item in info["Config"]["Env"])
    check_delivery(env, pool, requests, sha((build / "sandbox-runtime.tgz").read_bytes()))
    actual = docker("exec", guest, "sh", "-ec", "cat /etc/grasp-image-level; /grasp-bootstrap.sh version")
    if actual.splitlines() != [manifest["min_image"], manifest["version"]]:
        raise RuntimeError("wrong installed runtime or sandbox image level")
    logs = docker("logs", guest)
    if not re.search(r"\|\s*200\s*\|[^\n]*POST\s+.*\/api/login", logs) or "/ws?probe=ready" not in logs:
        raise RuntimeError("missing authenticated first request and bridge handshake")
    require_rejection(["docker", "exec", guest, "env", "-i", "PATH=/usr/local/bin:/usr/bin:/bin",
                       "GRASP_PROJECT_RUNTIME=1", "HOME=/tmp/legacy", "WORKSPACE_DIR=/root/workspace",
                       "ACP_BRIDGE_PASSWORD=fixture",
                       "GRASP_RUNNER_ID=old", "GRASP_RUNTIME_INSTANCE=old", "GRASP_RUNTIME_KEY=" + secrets.token_hex(32),
                       "GRASP_RUNTIME_SERVERS=wss://127.0.0.1:1/_grasp/runtime",
                       "/usr/local/bin/backend", "-gin-mode", "release", "-web", "/usr/local/share/backend/web"],
                      SAFE_ENV, "invalid runtime identity", ROOT)
    if any(old in logs for old in OLD_PATHS):
        raise RuntimeError("legacy guest traffic detected")
    print("ok   fresh volumes, pool manifest + git + runtime, /runner, login 200, bridge probe, old identity rejected")


def exercise_doctor(url, token, pool, build, manifest, requests):
    endpoint = url + "/_internal/doctor/sandboxes"
    headers = {"Authorization": "Bearer " + token}
    with urlopen(Request(endpoint, method="POST", headers=headers), timeout=200) as response:
        if response.status != 201:
            raise RuntimeError("diagnostic guest was not created")
        name = json.load(response)["id"]
    try:
        check_guest(pool, build, manifest, requests)
    finally:
        with urlopen(Request(endpoint + "/" + name, method="DELETE", headers=headers), timeout=40) as response:
            if response.status != 204:
                raise RuntimeError("diagnostic guest was not released")


def start_project(call, project):
    """Exercise the installed account without submitting a prompt or contacting a model."""
    def install(resource, **settings):
        return call("/api/installation/" + resource, settings, (200, 201, 204))

    credential = install("credentials", purpose="model_api", issuer="openai", name="Offline", value="synthetic")
    connection = install("model-connections", name="Offline", providerId="openai", protocol="openai-chat-completions",
                         baseUrl="http://127.0.0.1:1/v1", credentialId=credential["id"], auth={"scheme": "bearer"},
                         models=[{"id": "gpt-5", "source": "manual", "capabilities": {"toolCalls": True}}])
    model = install("model-configurations", name="Offline", backend="opencode",
                    binding={"kind": "connection", "connectionId": connection["id"], "modelId": "gpt-5"})
    install("bootstrap-onboarding", modelConfigurationId=model["id"], language="en")
    return start_conversation(call, project)


def conversation_request(project):
    return {"requestId": str(uuid.uuid4()), "projectId": project, "agentName": "Assistant"}


def start_conversation(call, project):
    chat = call("/api/conversations", conversation_request(project), (200, 201, 202))
    if not chat["id"] or not chat["sandboxId"] or chat["projectId"] != project:
        raise RuntimeError("first conversation is not bound to the requested project")
    deadline = time.monotonic() + 180
    while time.monotonic() < deadline:
        status = call("/api/sandboxes/" + str(chat["sandboxId"]))["status"]
        if status == "running":
            print("ok   first project conversation reached running", flush=True)
            return chat
        if status == "error":
            raise RuntimeError("first project launch failed")
        time.sleep(0.5)
    raise RuntimeError("first project did not reach running")
