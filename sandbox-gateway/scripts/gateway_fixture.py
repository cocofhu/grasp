"""Start a private Docker test pool with the same link TLS as local Compose."""

import json
import secrets
import socket
import sys
import subprocess
import time
from pathlib import Path
from urllib.error import URLError
from urllib.request import Request, urlopen


def provision_storage(config, work, postgres):
    sys.path.insert(0, str(Path(__file__).resolve().parents[2] / "scripts"))
    try:
        from backend_probe import configure_storage
        config["database"] = postgres.server
        configure_storage(config, work)
    finally:
        sys.path.pop(0)


def provision_postgres():
    sys.path.insert(0, str(Path(__file__).resolve().parents[2] / "scripts"))
    try:
        from backend_probe import TestPostgres
        return TestPostgres()
    finally:
        sys.path.pop(0)


def gateway_environment(work, key, port, env, *, control_port):
    """Keep sandbox-facing TLS separate from the private control listener."""
    tls = work / 'runner-tls'
    host = subprocess.check_output(
        ['docker', 'network', 'inspect', 'bridge', '--format', '{{(index .IPAM.Config 0).Gateway}}'],
        text=True,
    ).strip()
    pool = 'ci-' + secrets.token_hex(8)
    helper = Path(__file__).resolve().parents[2] / 'scripts' / 'runner-tls.sh'
    subprocess.run(['bash', helper, tls, host], check=True, stderr=subprocess.DEVNULL)
    with socket.socket() as backend, socket.socket() as guest:
        backend.bind(("127.0.0.1", 0))
        guest.bind(("", 0))
        reader = f"127.0.0.1:{backend.getsockname()[1]}"
        delivery = f"{host}:{guest.getsockname()[1]}"
    env.update(GRASP_BOOTSTRAP_ADDR=reader)
    return {
        'SBGW_RUNNER_CA_FILE': str(tls / 'tls.crt'),
        'SBGW_POOL_ID': pool,
        'SBGW_RUNNER_ADDR': f'{host}:{port}',
        'SBGW_RUNNER_TLS_DIR': str(tls),
        'SBGW_RUNNER_URL': f'wss://{host}:{port}/runner',
        'SBGW_BOOTSTRAP_ADDR': delivery,
        'SBGW_BOOTSTRAP_URL': 'http://' + delivery,
        'SBGW_BOOTSTRAP_SOURCE': 'http://' + reader,
        'SBGW_API_KEYS': key,
        'SBGW_CONTROL_ADDR': f'127.0.0.1:{control_port}',
    }


def wait_gateway(env, process, timeout):
    """Require a ready control plane and its authenticated Docker contract before starting Grasp."""
    base = "http://" + env["SBGW_CONTROL_ADDR"]
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        if process.poll() is not None:
            raise RuntimeError(f"Gateway exited with {process.returncode}")
        try:
            with urlopen(base + "/readyz", timeout=3) as response:
                if response.status == 200:
                    break
        except (URLError, OSError):
            pass
        time.sleep(0.1)
    else:
        raise RuntimeError("Gateway readiness timed out")
    req = Request(base + "/api/v1/capabilities", headers={"Authorization": "Bearer " + env["SBGW_API_KEYS"]})
    with urlopen(req, timeout=5) as response:
        caps = json.load(response)
    if caps.get("version") != 2 or caps.get("driver") != "docker" or not caps.get("defaultImage"):
        raise RuntimeError("unexpected Gateway capabilities")
    if "SBGW_DOCKER_IMAGE" in env and caps["defaultImage"] != env["SBGW_DOCKER_IMAGE"]:
        raise RuntimeError("Gateway selected a different image")
    print("ok   Gateway /readyz then authenticated capabilities v2", flush=True)


def server_pool(pool_config):
    return {
        'id': pool_config['SBGW_POOL_ID'],
        'control_url': 'http://' + pool_config['SBGW_CONTROL_ADDR'],
        'api_key': pool_config['SBGW_API_KEYS'],
    }


def remove_test_guests(pool):
    if not pool:
        return
    ids = subprocess.check_output(
        ['docker', 'ps', '-aq', '--filter', f'label=grasp.gateway.id={pool}'], text=True,
    ).split()
    if ids:
        subprocess.run(['docker', 'rm', '-fv', *ids], check=True)
