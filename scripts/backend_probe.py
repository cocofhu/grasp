"""Shared HTTP probes for isolated Grasp test installations."""
import atexit
import base64
import functools
import logging
import subprocess
from http.cookiejar import CookieJar
import json
import os
import secrets
from pathlib import Path
import socket
import sys
import time
from urllib.error import HTTPError, URLError
from urllib.request import HTTPCookieProcessor, Request, build_opener, urlopen
import uuid


ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "sandbox-gateway/scripts"))
try:
    import gateway_fixture
finally:
    sys.path.pop(0)

SAFE_ENV = {key: os.environ[key] for key in ("PATH", "HOME", "LANG", "LC_ALL", "TZ") if key in os.environ}


def free_port():
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        return sock.getsockname()[1]


def server_ports(gateway):
    """Keep planned listeners distinct even if the OS reissues a free port before launch."""
    used = {int(gateway[key].rsplit(":", 1)[1]) for key in (
        "SBGW_RUNNER_ADDR", "SBGW_CONTROL_ADDR", "SBGW_BOOTSTRAP_ADDR", "SBGW_BOOTSTRAP_SOURCE",
    )}
    while True:
        port = free_port()
        if port not in used:
            used.add(port)
            yield port


def gateway_redis():
    """Allocate a private, disposable Redis for a probe."""
    node = subprocess.check_output(
        ["docker", "run", "--rm", "-d", "-p", "127.0.0.1::6379", "redis:7-alpine",
         "redis-server", "--save", "", "--appendonly", "no"], text=True, timeout=180).strip()
    atexit.register(subprocess.run, ["docker", "rm", "-fv", node],
                    stdout=subprocess.DEVNULL, check=False, timeout=30)
    subprocess.run(["docker", "exec", node, "sh", "-ec",
                    "until redis-cli ping | grep -q PONG; do sleep .25; done"],
                   check=True, timeout=30)
    port = subprocess.check_output(["docker", "port", node, "6379/tcp"],
                                   text=True, timeout=10).strip().rsplit(":", 1)[1]
    return f"redis://127.0.0.1:{port}/0"


class TestPostgres:
    """Isolate a smoke run in the same PostgreSQL layout as local Compose."""

    def __init__(self):
        init = Path(__file__).resolve().parents[1] / "deploy/postgres/init.sql"
        passwords = {key: secrets.token_hex(32) for key in
                     ("POSTGRES_PASSWORD", "GRASP_PG_SERVER_PASSWORD", "GRASP_PG_GATEWAY_PASSWORD")}
        self.node = subprocess.check_output(
            ["docker", "run", "--rm", "-d", "-p", "127.0.0.1::5432",
             "-v", f"{init}:/docker-entrypoint-initdb.d/10-grasp.sql:ro",
             *[flag for key in passwords for flag in ("-e", key)], "postgres:16"],
            env={**os.environ, **passwords}, text=True, timeout=180).strip()
        atexit.register(subprocess.run, ["docker", "rm", "-fv", self.node],
                        stdout=subprocess.DEVNULL, check=False, timeout=30)
        port = subprocess.check_output(["docker", "port", self.node, "5432/tcp"],
                                       text=True).strip().rsplit(":", 1)[1]

        def dsn(user, key):
            return f"postgresql://{user}:{passwords[key]}@127.0.0.1:{port}/{user}?sslmode=disable"

        self.server = {"driver": "postgres", "dsn": dsn("grasp", "GRASP_PG_SERVER_PASSWORD")}
        self.gateway = {"SBGW_REDIS_URL": gateway_redis(), "SBGW_DB_DRIVER": "postgres", "SBGW_DB_DSN": dsn("grasp_gateway", "GRASP_PG_GATEWAY_PASSWORD")}
        subprocess.run(["docker", "exec", self.node, "sh", "-ec",
                        "until pg_isready -q -h 127.0.0.1 -U postgres; do sleep .25; done"],
                       check=True, timeout=60)

    @functools.cached_property
    def server_redis(self):
        return gateway_redis()

    def sql(self, statement, database="grasp", *, user=None):
        return subprocess.check_output(
            ["docker", "exec", self.node, "psql", "-XAt", "-v", "ON_ERROR_STOP=1",
             "-U", user or database, "-d", database, "-c", statement], text=True, timeout=20).strip()


@functools.cache
def test_bucket():
    """Share a private, loopback S3 endpoint across processes in this drill."""
    import boto3
    from moto.server import ThreadedMotoServer

    logging.getLogger("werkzeug").setLevel(logging.WARNING)
    server = ThreadedMotoServer(ip_address="127.0.0.1", port=0, verbose=False)
    server.start()
    atexit.register(server.stop)
    host, port = server.get_host_and_port()
    endpoint = f"http://{host}:{port}"
    client = boto3.client("s3", endpoint_url=endpoint, region_name="us-east-1",
                          aws_access_key_id="test", aws_secret_access_key="test")
    client.create_bucket(Bucket="grasp-test")
    if client.list_objects_v2(Bucket="grasp-test")["KeyCount"]:
        raise RuntimeError("S3 test bucket is not empty")
    return {"bucket": "grasp-test", "access_key_id": "test", "secret_access_key": "test",
            "path_style": True, "endpoint": endpoint}


def configure_storage(config, secrets_dir, storage=None):
    secrets_dir.mkdir(exist_ok=True)
    ssh_key = secrets_dir / "sandbox-key"
    if not ssh_key.exists():
        subprocess.run(["ssh-keygen", "-q", "-t", "ed25519", "-f", str(ssh_key), "-N", ""], check=True)
    config.setdefault("security", {}).setdefault("secrets_key", base64.b64encode(secrets.token_bytes(32)).decode())
    config["sandbox"]["ssh_key_path"] = str(ssh_key)
    config["storage"] = {"s3": storage or test_bucket()}


def write_config(work, port, *, database, gateway, mcp_port=None, runtime=None, cluster=False,
                 secrets_dir=None, master_key=None, storage=None):
    data = work / "data"
    data.mkdir(exist_ok=True)
    url = f"http://127.0.0.1:{port}"
    config = work / "config.json"
    settings = {
        "server": {"port": port, "cluster": cluster, "deployment_mode": "local-demo", "public_advertise": url},
        "database": database,
        "security": {"secrets_key": master_key or base64.b64encode(secrets.token_bytes(32)).decode("ascii")},
        "sandbox": {"pools": [{"id": gateway["SBGW_POOL_ID"],
                               "control_url": "http://" + gateway["SBGW_CONTROL_ADDR"],
                               "api_key_env": "GRASP_GATEWAY_SECRET"}],
                    "opencode_catalog_url": "http://127.0.0.1:1",
                    "work_dir": str(data / "sandbox")},
        "plugins": {"ssh-gateway": {"enabled": False}},
    }
    if mcp_port is not None:
        mcp_addr = f"127.0.0.1:{mcp_port}"
        settings["server"].update(mcp_listen=mcp_addr, mcp_advertise="http://" + mcp_addr)
    if runtime:
        settings["sandbox"]["runtime_bundle"] = str(runtime)
    configure_storage(settings, secrets_dir or work, storage)
    config.write_text(json.dumps(settings))
    config.chmod(0o600)
    return config, url


def wait_ready(url, process, timeout):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        if process.poll() is not None:
            raise RuntimeError(f"server exited with {process.returncode}")
        try:
            with urlopen(url + "/api/health", timeout=1) as response:
                health = json.load(response)
                if response.status == 200 and health.get("ready") is True:
                    return health
        except (URLError, OSError, ValueError):
            pass
        time.sleep(0.1)
    raise RuntimeError(f"server not ready after {timeout}s")


def check_page_harness(url, product, plugins):
    """Compare the real route with the build selection and the published Web asset."""
    enabled = "page-harness" in plugins
    asset = product / "web/dist/preview-pick.js"
    if asset.is_file() != (enabled and "web" in plugins):
        raise RuntimeError("Page Harness asset does not match the selected plugins")
    try:
        with urlopen(url + "/preview-pick.js", timeout=10) as response:
            if not enabled or response.headers.get_content_type() != "application/javascript":
                raise RuntimeError("unexpected Page Harness route")
            script = response.read()
    except HTTPError as error:
        if not enabled and error.code == 404:
            print("ok   GET /preview-pick.js returned 404")
            return
        raise RuntimeError(f"unexpected Page Harness status {error.code}") from error
    if b"__graspPreviewPick" not in script or (asset.is_file() and asset.read_bytes() != script):
        raise RuntimeError("Page Harness script is missing or differs from the Web build")


def exercise_api(url, setup_code, plugins, switch=None):
    cookies = CookieJar()
    client = build_opener(HTTPCookieProcessor(cookies))

    def call(path, body=None, expected=(200,)):
        data = json.dumps(body).encode() if body is not None else None
        req = Request(url + path, data=data, headers={"Content-Type": "application/json", "Origin": url})
        try:
            with client.open(req, timeout=10) as response:
                if response.status in expected:
                    return None if response.status == 204 else json.load(response)
                status = response.status
        except HTTPError as error:
            status = error.code
            error.close()
            if status in expected:
                return None
        raise RuntimeError(f"{path} returned {status}, expected {expected}")

    if switch is None:
        call("/", expected=(404,))
    credentials = {"username": "smoke-admin", "password": secrets.token_urlsafe(24)}
    call("/api/auth/setup", {**credentials, "setupCode": setup_code, "redirect": "/"}, expected=(201,))
    call("/api/auth/me")
    cookies.clear()
    call("/api/auth/login", credentials)
    if call("/api/auth/me")["username"] != credentials["username"]:
        raise RuntimeError("login did not authenticate the installed account")
    path = "/api/projects"
    if call(path)["projects"]:
        raise RuntimeError("new account already has projects")
    project = {"requestId": str(uuid.uuid4()), "name": "Smoke project", "repos": []}
    first = call(path, project, (200, 201))
    if switch:
        url = switch()
        call("/api/auth/me")
    retry = call(path, project, (200, 201))
    if not first["id"] or retry["id"] != first["id"] or [p["id"] for p in call(path)["projects"]] != [first["id"]]:
        raise RuntimeError("project retry did not reuse the first receipt")
    call("/api/artifacts", expected=(200,) if "artifact" in plugins else (404,))
    call("/api/conversations/references/search", expected=(200, 400) if "reference" in plugins else (404,))
    print("ok   HTTP setup, login, two project requests with one project and selected feature routes")
    return call, first["id"]
