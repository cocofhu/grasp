#!/usr/bin/env python3
"""Fresh Server + two Gateway processes. One E2B allocation, one injected failure."""

import argparse
import base64
from contextlib import ExitStack
import hashlib
import ipaddress
import json
import os
from pathlib import Path
import secrets
import subprocess
import tempfile
import time
from urllib.parse import urlencode, urlsplit
import uuid

import requests
import websocket

from backend_probe import ROOT, SAFE_ENV, TestPostgres, free_port, wait_ready, write_config
from e2b_drill import Changes, require, standard_profile, wake_pending, workspace_command, workspace_result
from e2b_fixture import Handler, docker, fixture, serve
from startup_probe import start_project


def until(what, check, timeout=180):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        if check():
            return
        time.sleep(0.5)
    raise RuntimeError(f"timed out waiting for {what}")


def settings(stack, args):
    if args.mock_image:
        key = secrets.token_hex()
        return key, *fixture(stack, args.mock_image, key)
    require(args.gateway_ip, "--embed-template requires --gateway-ip")
    ip = ipaddress.IPv4Address(args.gateway_ip)
    require(ip.is_private and not ip.is_unspecified and not ip.is_loopback, "expected dedicated private gateway IP")
    report = json.loads(args.embed_template.read_text())
    profile = standard_profile(report, ROOT / "sandbox-gateway/sandbox")
    api, proxy = os.environ["E2B_API_URL"], os.environ["E2B_SANDBOX_URL"]
    origins = set()
    for origin in (api, proxy):
        u = urlsplit(origin)
        require(u.scheme in ("http", "https") and u.hostname and not u.username and not u.password
                and not u.query and not u.fragment and not u.path, "expected an isolated Embed origin")
        origins.add((u.scheme, u.hostname, u.port or (443 if u.scheme == "https" else 80)))
    require(api != proxy and len(origins) == 2 and os.environ.get("E2B_API_KEY"), "expected separate control and private proxy endpoints")
    print(f'template={profile["templateID"]} build={report["buildID"]} available_bytes={report["workspaceAvailableBytes"]}')
    return os.environ.pop("E2B_API_KEY"), str(ip), api, proxy, profile


class Fault(Changes):
    """Forward the control API once. Never log API bodies, headers or URLs."""

    def __init__(self, api, key, action, template):
        super().__init__(template)
        self.api, self.key, self.action = api, key, action
        self.target = None
        self.fired = False
        self.completed = False
        self.cut_at = None

    def relay(self, stack):
        class Relay(Handler):
            def route(handler, path, body):
                if handler.headers.get("X-API-Key") != self.key:
                    return handler.reply(None, 403)
                action = None
                if handler.command != "GET":
                    try:
                        action = self.authorize(handler.command, handler.path, body)
                    except RuntimeError:
                        return handler.reply(None, 409)
                    if action == "create":
                        print(f"owner={self.owner} allocation={self.allocation} keep=1", flush=True)
                res = requests.request(handler.command, self.api + handler.path, data=body, timeout=60,
                                       headers={"X-API-Key": self.key, "Content-Type": "application/json"},
                                       allow_redirects=False)
                if action == "create" and res.status_code == 201:
                    self.created(res.json())
                if (not self.fired and action == self.action
                        and res.status_code in ((204,) if self.action == "pause" else (200, 201))):
                    self.cut_at = time.monotonic()
                    self.target.kill()
                    self.target.wait(timeout=10)
                    self.fired = True
                    print(f"cut B after {self.action} HTTP {res.status_code}, before delivery", flush=True)
                    return
                handler.send_response(res.status_code)
                for name in ("Content-Type", "X-Next-Token"):
                    if name in res.headers:
                        handler.send_header(name, res.headers[name])
                handler.end_headers()
                handler.wfile.write(res.content)
            do_PUT = do_PATCH = Handler.do_POST
        return serve(stack, Relay)

    def verify(self, case):
        if self.completed:
            renewals = self.check(case, cleaned=True)
            print(f"ok   one owned delete, lease renewals={renewals}", flush=True)
        require(not self.failure, self.failure)

    def inventory(self, state=None):
        labels = {"grasp.gateway.owner": self.owner, "grasp.gateway.driver": "e2b"}
        response = requests.get(self.api + "/v2/sandboxes", headers={"X-API-Key": self.key}, timeout=20,
                                params={"metadata": urlencode(labels), "limit": 100, "state": "running,paused"},
                                allow_redirects=False)
        require(response.status_code == 200 and not response.headers.get("X-Next-Token"), "incomplete provider inventory")
        rows = response.json()
        if not state:
            require(rows == [], "expected zero running and paused guests for this installation")
            return
        require(isinstance(rows, list) and len(rows) == 1, "expected exactly one guest")
        row = rows[0]
        labels["grasp.gateway.id"] = self.allocation
        require(row["state"] == state and all(row["metadata"].get(k) == v for k, v in labels.items()),
                "provider state or ownership mismatch")
        require(self.guest and row["sandboxID"] == self.guest, "native resume replaced the guest")
        require(row["templateID"] == self.template, "provider inventory template mismatch")
        print(f"guest={self.guest} {state}=1", flush=True)


def pool(stack, work, address, common, gateway, source=None, *, forwarded=False):
    ports = set()

    def listener():
        port = free_port()
        while port in ports:
            port = free_port()
        ports.add(port)
        return f"127.0.0.1:{port}"

    edge = work / "edge"
    edge.mkdir()
    pem = edge / "tls.pem"
    crt = work / "ca.crt"
    key = work / "tls.key"
    subprocess.run(["openssl", "req", "-nodes", "-x509", "-newkey", "rsa:2048", "-days", "1",
                    "-subj", "/CN=grasp-drill", "-addext", f"subjectAltName=IP:127.0.0.1,IP:{address}",
                    "-keyout", key, "-out", crt], check=True, stderr=subprocess.DEVNULL)
    pem.write_bytes(crt.read_bytes() + key.read_bytes())
    peers = {name: listener() for name in "ab"}
    controls = {name: listener() for name in peers}
    runner, bootstrap, control = f"{address}:18443", f"{address}:18091", listener()
    # With an SSH reverse forward, only the advertised address and TLS
    # identity are on the Embed host. Both local listeners stay on loopback.
    bind = "127.0.0.1" if forwarded else address
    source = source or listener()
    common.update(SBGW_BOOTSTRAP_URL="http://" + bootstrap, SBGW_BOOTSTRAP_SOURCE="http://" + source,
                  SBGW_RUNNER_URL=f"wss://{runner}/runner", SBGW_RUNNER_CA_FILE=str(crt), SSL_CERT_FILE=str(crt),
                  SBGW_REPLICA_ORIGINS=",".join(f"{k}=https://{v}" for k, v in peers.items()))
    # Pin Runner and bootstrap to A. Server calls B, switching to A on failure.
    proxy = """defaults
    mode tcp
    retries 0
    timeout connect 5s
    timeout client 20m
    timeout server 20m
"""
    processes = {}
    for name in peers:
        reg, boot = listener(), listener()
        env = dict(common, SBGW_REPLICA_ID=name, SBGW_RUNNER_ADDR=reg,
                   SBGW_BOOTSTRAP_ADDR=boot, SBGW_CONTROL_ADDR=controls[name])
        process = launch(stack, work, [gateway], env, f"gateway-{name}")
        processes[name] = process
        url = "http://" + controls[name]
        until(f"Gateway {name}", lambda: ready(url, process))
        caps = requests.get(url + "/api/v1/capabilities", timeout=5,
                            headers={"Authorization": "Bearer " + common["SBGW_API_KEYS"]}).json()
        require(caps["driver"] == "e2b" and caps["version"] == 2, "unexpected driver")
        proxy += f"listen peer-{name}\n    bind {peers[name]} ssl crt /edge/tls.pem\n    server {name} {controls[name]}\n"
        if name == "a":
            proxy += f"listen runner\n    bind {bind}:18443 ssl crt /edge/tls.pem\n    server a {reg}\n"
            proxy += f"listen bootstrap\n    bind {bind}:18091\n    server a {boot}\n"
    proxy += f"""listen control
    bind {control}
    server b {controls['b']} check inter 250ms fall 1 rise 1
    server a {controls['a']} backup
"""
    (edge / "haproxy.cfg").write_text(proxy)
    node = docker("run", "--rm", "-d", "--network", "host", "--user", "0",
                  "-v", f"{edge}:/edge:ro", "haproxy:3.0-alpine", "haproxy", "-f", "/edge/haproxy.cfg")
    stack.callback(docker, "rm", "-f", node)
    until("private control balancer", lambda: ready("http://" + control, processes["b"]), 30)
    return processes, controls, control, source


def launch(stack, work, cmd, env, name):
    log = stack.enter_context((work / (name + ".log")).open("w"))
    proc = subprocess.Popen(cmd, cwd=work, env=env, stdout=log, stderr=subprocess.STDOUT)

    def stop():
        if proc.poll() is None:
            proc.terminate()
            try:
                proc.wait(timeout=30)
            except subprocess.TimeoutExpired:
                proc.kill()
                proc.wait()

    stack.callback(stop)
    return proc


def ready(url, process):
    require(process.poll() is None, "Gateway exited")
    try:
        return requests.get(url + "/readyz", timeout=2).status_code == 200
    except requests.ConnectionError:
        return False


def terminal(session, url, path, marker, write=False):
    # Split the expected output so the PTY's command echo can never pass.
    cookie = "; ".join(f"{k}={v}" for k, v in session.cookies.items())
    sock = websocket.create_connection("ws" + url[4:] + path + "/terminal", origin=url, cookie=cookie, timeout=30)
    try:
        phase = "initial write" if write else "restored read"
        cmd = workspace_command(marker, write)
        sock.send(json.dumps({"type": "input", "data": cmd + "\r"}))
        received = b""
        while len(received) < 65536:
            try:
                data = sock.recv()
            except websocket.WebSocketTimeoutException:
                raise RuntimeError(f"{phase}: SSH marker response timed out") from None
            require(isinstance(data, bytes) and data, f"{phase}: terminal closed before confirmation")
            received += data
            if workspace_result(received, marker, phase):
                print(f"ok   {phase}: SSH marker SHA-256 and workspace 700:0:0", flush=True)
                return
        raise RuntimeError(f"{phase}: missing SSH confirmation")
    finally:
        sock.close()


def start_pool(stack, work, postgres, fault, gateway, pool_id, key, address, proxy, profile, source=None, *, forwarded=False):
    secret = secrets.token_hex(32)
    cfg = work / "gateway.json"
    cfg.write_text(json.dumps({"driver": "e2b", "server": {"finalizeTimeoutSeconds": 1200},
                               "e2b": {"templates": {"standard": profile}, "bootTimeoutSeconds": 600,
                                       "autoPause": True, "leaseSeconds": 3600, "renewIntervalSeconds": 300}}))
    common = dict(SAFE_ENV, HOME=str(work), SBGW_POOL_ID=pool_id,
                  SBGW_DRIVER="e2b", SBGW_API_KEYS=secret, SBGW_CONFIG=str(cfg),
                  SBGW_E2B_API_URL=fault.relay(stack), SBGW_E2B_API_KEY=key, SBGW_E2B_SANDBOX_URL=proxy,
                  SBGW_STATE_KEY=base64.b64encode(secrets.token_bytes(32)).decode(), **postgres.gateway)
    procs, controls, control, source = pool(stack, work, address, common, gateway, source, forwarded=forwarded)
    fault.target = procs["b"]

    def sql(query):
        return postgres.sql(query, "grasp_gateway")

    fault.owner = sql("SELECT installation_id FROM gateway_bootstrap")
    require(fault.owner, "missing installation ID")
    fault.inventory()
    return common, procs, controls, control, source, sql


def exercise(stack, args, work):
    key, address, api, proxy, profile = settings(stack, args)
    # The drill never uses credentials, proxies or cloud defaults from the host.
    os.environ.clear()
    os.environ.update(SAFE_ENV, HOME=str(work))
    fault = Fault(api, key, "connect" if args.case == "connect" else "pause", profile["templateID"])
    stack.callback(fault.verify, args.case)
    postgres = TestPostgres()
    common, procs, controls, control, source, sql = start_pool(
        stack, work, postgres, fault, args.gateway.resolve(), "drill-" + secrets.token_hex(5),
        key, address, proxy, profile)
    secret = common["SBGW_API_KEYS"]
    config, url = write_config(work, free_port(), database=postgres.server, runtime=args.runtime.resolve(),
                               mcp_port=free_port(), gateway=dict(common, SBGW_CONTROL_ADDR=control))
    env = dict(SAFE_ENV, HOME=str(work), GRASP_REDIS_URL=postgres.server_redis, GRASP_GATEWAY_SECRET=secret, GRASP_BOOTSTRAP_ADDR=source)
    server = args.server.resolve()
    process = launch(stack, work, [server, config], env, "server")
    wait_ready(url, process, 120)
    setup = subprocess.check_output([server, "setup-code", config], env=env, cwd=work, text=True).strip()
    session = stack.enter_context(requests.Session())
    session.headers.update(Origin=url)

    def call(path, body=None, expected=(200,)):
        res = session.request("POST" if body is not None else "GET", url + path, json=body, timeout=1200)
        require(res.status_code in expected, f"{path} HTTP {res.status_code}")
        return res.json() if res.content and res.ok else None

    auth = {"Authorization": "Bearer " + secret}

    def gateway_url(replica):
        return "http://" + controls[replica] + "/api/v1/sandboxes/" + fault.allocation

    def cleanup():
        if fault.allocation:
            require(sql("SELECT id FROM sandboxes") in ("", fault.allocation), "unexpected allocation in pool")
            response = requests.delete(gateway_url("a"), headers=auth, timeout=180)
            require(response.status_code in (200, 204, 404), f"cleanup HTTP {response.status_code}")
        fault.inventory()
        require(sql("SELECT count(*) FROM gateway_state WHERE name LIKE 'e2b/%'") == "0", "journal still present")
        print("ok   scoped cleanup running=0 paused=0 journals=0", flush=True)

    stack.callback(cleanup)
    call("/api/auth/setup", {"username": "drill-admin", "password": secrets.token_urlsafe(24),
                             "setupCode": setup, "redirect": "/"}, (201,))
    request_id = str(uuid.uuid4())
    print(f"pool={common['SBGW_POOL_ID']} project_request={request_id}", flush=True)
    project = call("/api/projects", {"requestId": request_id, "name": "E2B drill", "repos": []}, (200, 201))
    start_project(call, project["id"])
    rows = call("/api/sandboxes")
    require(len(rows) == 1 and rows[0]["status"] == "running", "expected one running sandbox")
    path = "/api/sandboxes/" + str(rows[0]["id"])
    fault.inventory("running")

    def binding(replica):
        res = requests.get(gateway_url(replica), headers=auth, timeout=15)
        row = res.json()
        require(res.ok and row["id"] == fault.allocation and row["runnerOnline"] and row["status"] == "running",
                "no live Runner for the allocation")
        return row["runtimeBinding"]

    before = binding("b")
    require(before and before == binding("a"), "different Runner bindings across peers")
    original_name = postgres.sql("SELECT name FROM sandboxes")
    native = base64.urlsafe_b64encode(fault.allocation.encode()).decode().rstrip("=")
    require(original_name == f"gw_{common['SBGW_POOL_ID']}_{native}", "Server allocation or pool mismatch")
    print(f"server_id={rows[0]['id']} before binding={before[:12]} live Runner visible on both replicas", flush=True)
    marker = secrets.token_hex(32)
    terminal(session, url, path, marker, write=True)

    def resident():
        return postgres.sql("SELECT status, recovery_kind, recovery_phase FROM sandboxes")

    def gateway_state():
        return sql("SELECT status FROM sandboxes")

    if args.case == "connect":
        call(path + "/stop", {})
        fault.inventory("paused")
        call(path + "/wake", {}, (503,))
        require(fault.fired and gateway_state() == "creating", "lost Connect was not pending")
        print("ok   Gateway creating after lost Connect", flush=True)
        fault.inventory("running")
    else:
        call(path + "/stop", {}, (409, 503))
        require(fault.fired and gateway_state() == "stopping" and resident() == "saving|snapshot|releasing",
                "interrupted release intent missing")
        fault.inventory("paused")
        print("ok   Gateway stopping and Server saving snapshot/releasing", flush=True)
        if args.case == "auto":
            until("Server sweep to confirm release", lambda: resident() == "stopped|snapshot|")
            require(gateway_state() == "stopped", "automatic confirmation missing")
            print(f"ok   Server sweep confirmed release in {time.monotonic() - fault.cut_at:.1f}s", flush=True)
            fault.inventory("paused")
    require(procs["a"].poll() is None and procs["b"].poll() is not None, "wrong surviving peer")
    until("peer control", lambda: ready("http://" + control, procs["a"]))
    if args.case == "wake":
        require(gateway_state() == "stopping", "wake missed pending Gateway stop")
        request = session.prepare_request(requests.Request("POST", url + path + "/wake", json={}))
        wake_pending(postgres, rows[0]["id"], request)
    else:
        call(path + "/wake", {})
    require(resident() == "running|snapshot|" and binding("a") == before, "resume changed binding or state")
    require(postgres.sql("SELECT name FROM sandboxes") == original_name, "Server allocation changed")
    terminal(session, url, path, marker)
    fault.inventory("running")
    fault.check(args.case)
    fault.completed = True
    print(f"ok   {args.case} binding={before[:12]} creates=1 pauses=1 connects={fault.calls.count('connect')}", flush=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    for name in ("server", "gateway", "runtime"):
        parser.add_argument("--" + name, type=Path, required=True)
    mode = parser.add_mutually_exclusive_group(required=True)
    mode.add_argument("--mock-image", help="local disposable Docker fixture, no E2B calls")
    mode.add_argument("--embed-template", type=Path, help="private prepare-template.py report for a fresh Embed pool")
    parser.add_argument("--gateway-ip", help="guest-reachable IP on this isolated host")
    parser.add_argument("--case", choices=("auto", "wake", "connect"), required=True)
    args = parser.parse_args()
    os.umask(0o077)
    revision = subprocess.check_output(["git", "rev-parse", "HEAD"], cwd=ROOT, text=True).strip()
    digest = hashlib.sha256()
    with args.runtime.open("rb") as stream:
        for block in iter(lambda: stream.read(1 << 20), b""):
            digest.update(block)
    checksum = digest.hexdigest()
    print(f"source={revision} runtime_sha256={checksum}", flush=True)
    print("Docker provider simulation" if args.mock_image else "operator-provided E2B Embed", flush=True)
    with tempfile.TemporaryDirectory(prefix="grasp-e2b-") as tmp, ExitStack() as stack:
        exercise(stack, args, Path(tmp))


if __name__ == "__main__":
    main()
