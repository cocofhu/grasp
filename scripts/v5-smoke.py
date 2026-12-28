#!/usr/bin/env python3
"""Run one V5 scenario on fresh, disposable pools without a model or a UI."""
import argparse
from contextlib import ExitStack
import hashlib
import json
import os
from pathlib import Path
import secrets
import subprocess
import tempfile
from urllib.parse import urlsplit
import uuid

import boto3
import redis
import requests

from backend_probe import ROOT, SAFE_ENV, TestPostgres, free_port, wait_ready, write_config
from e2b_drill import require
from e2b_fixture import docker
from k8s_probe import wait
from startup_probe import start_conversation, start_project
from v5_pools import E2B, open_pools


def minio(stack):
    image = next(line.split()[-1] for line in (ROOT / "compose.release.yaml").read_text().splitlines()
                 if "image: &local-s3-image " in line)
    password = secrets.token_hex(32)
    node = subprocess.check_output(
        ["docker", "run", "--rm", "-d", "-p", "127.0.0.1::9000", "-e", "MINIO_ROOT_USER=grasp",
         "-e", "MINIO_ROOT_PASSWORD", image, "server", "/data"],
        text=True, env=dict(os.environ, MINIO_ROOT_PASSWORD=password), timeout=180).strip()
    stack.callback(docker, "rm", "-fv", node)
    url = "http://" + docker("port", node, "9000/tcp")

    def ready():
        try:
            return requests.get(url + "/minio/health/ready", timeout=2).status_code == 200
        except requests.ConnectionError:
            return False

    wait("private MinIO", ready, 60)
    client = boto3.client("s3", endpoint_url=url, region_name="us-east-1",
                          aws_access_key_id="grasp", aws_secret_access_key=password)
    client.create_bucket(Bucket="grasp-test")
    return client, dict(bucket="grasp-test", access_key_id="grasp", secret_access_key=password,
                        endpoint=url, path_style=True)


def second_database(postgres):
    password = secrets.token_hex(32)
    subprocess.run(["docker", "exec", "-i", postgres.node, "psql", "-Xq", "-v", "ON_ERROR_STOP=1", "-U", "postgres"],
                   input=f"""CREATE ROLE grasp_b LOGIN PASSWORD '{password}';
CREATE DATABASE grasp_b OWNER grasp_b;
REVOKE CONNECT ON DATABASE grasp_b FROM PUBLIC;
""", text=True, check=True, timeout=30, capture_output=True)
    port = urlsplit(postgres.server["dsn"]).port
    return dict(driver="postgres", dsn=f"postgresql://grasp_b:{password}@127.0.0.1:{port}/grasp_b?sslmode=disable")


class Entry:
    def __init__(self, stack, args, root, pg, storage, pools, second=False):
        self.stack, self.server, self.pg = stack, args.server, pg
        self.db = "grasp_b" if second else "grasp"
        self.work = root / self.db
        self.work.mkdir()
        database = second_database(pg) if second else pg.server
        self.env = dict(SAFE_ENV, HOME=str(self.work), GRASP_REDIS_URL=pg.gateway["SBGW_REDIS_URL"],
                        GRASP_BOOTSTRAP_ADDR=pools[0].source, **{p.key: p.secret for p in pools})
        self.config, self.url = write_config(
            self.work, free_port(), database=database, gateway={"SBGW_POOL_ID": pools[0].name,
            "SBGW_CONTROL_ADDR": pools[0].control}, mcp_port=free_port(), runtime=args.runtime, storage=storage)
        self.settings = json.loads(self.config.read_text())
        self.settings["sandbox"]["pools"] = [p.config() for p in pools]
        self.session = stack.enter_context(requests.Session())
        self.session.headers.update(Origin=self.url)
        self.start(pools[0])
        self.identity = self.sql("select identity from installations")
        require(self.identity, "missing installation identity")
        code = subprocess.run([args.server, "setup-code", self.config], cwd=self.work, env=self.env, check=True,
                              capture_output=True, timeout=30, text=True).stdout.strip()
        self.call("/api/auth/setup", dict(username="v5-admin", password=secrets.token_urlsafe(24),
                  setupCode=code, redirect="/"), (201,))
        self.authenticated()

    def sql(self, query):
        return self.pg.sql(query, self.db)

    def allocation(self, project):
        return self.sql(f"select name from sandboxes where project_id='{uuid.UUID(project)}'")

    def start(self, pool):
        self.settings["sandbox"]["default_pool"] = pool.name
        self.config.write_text(json.dumps(self.settings))
        self.process = E2B.launch(self.stack, self.work, [self.server, self.config], self.env, pool.name)
        wait_ready(self.url, self.process, 120)

    def authenticated(self):
        require(self.call("/api/auth/me")["username"] == "v5-admin", "wrong account")

    def call(self, path, body=None, expected=(200,), raw=False):
        res = self.session.request("POST" if body is not None else "GET", self.url + path, json=body,
                                   allow_redirects=False, timeout=1200)
        require(res.status_code in expected, f"{self.db} {path} HTTP {res.status_code}")
        if res.ok and res.content:
            return res.content if raw else res.json()

    def create(self, pool, first=True):
        name = "Twin" if first else "Second"
        project = self.call("/api/projects", dict(requestId=str(uuid.uuid4()), name=name, repos=[]), (200, 201))
        chat = (start_project if first else start_conversation)(self.call, project["id"])
        return Run(self, pool, project["id"], chat)


class Run:
    target = sibling = artifact = None

    def __init__(self, entry, pool, project, chat):
        self.entry, self.pool, self.project = entry, pool, project
        self.session, self.sandbox = chat["id"], chat["sandboxId"]
        self.marker = secrets.token_hex(32)
        self.check(write=True)

    def check(self, write=False):
        self.entry.authenticated()
        self.pool.observe(self.entry, self.project)
        path = "/api/sandboxes/" + str(self.sandbox)
        require(self.entry.call(path)["status"] == "running", "sandbox not running")
        E2B.terminal(self.entry.session, self.entry.url, path, self.marker, write)


def exercise(stack, work, args):
    # Read only the explicit Embed settings before dropping host defaults.
    embed_settings = E2B.settings(stack, args) if args.embed_template else None
    os.environ.clear()
    os.environ.update(SAFE_ENV, HOME=str(work))
    if args.mock_image:
        embed_settings = E2B.settings(stack, args)
    cluster, embed = open_pools(stack, work, args, embed_settings)
    pg = TestPostgres()
    objects, storage = minio(stack)
    if args.case == "routing":
        entry = Entry(stack, args, work, pg, storage, [cluster, embed])
        left = entry.create(cluster)
        embed.empty()
        entry.process.terminate()
        require(entry.process.wait(timeout=30) == 0, "Server shutdown failed")
        entry.start(embed)
        require(entry.identity == entry.sql("select identity from installations"), "installation changed")
        left.check()
        right = entry.create(embed, first=False)
        require(left.sandbox != right.sandbox, "expected distinct residents in one installation")
    else:
        left = Entry(stack, args, work, pg, storage, [cluster]).create(cluster)
        right = Entry(stack, args, work, pg, storage, [embed], second=True).create(embed)
        require(left.sandbox == right.sandbox, "expected colliding local sandbox IDs")
        cache = redis.Redis.from_url(pg.gateway["SBGW_REDIS_URL"])
        stack.callback(cache.close)
    require(cluster.binding != embed.binding and left.project != right.project, "expected distinct pool bindings and projects")
    for change in (None, cluster, embed):
        if change:
            change.switch()
        for run in (left, right):
            run.check()
        if args.case == "entries":
            from v5_entries import verify
            verify(args.probe, left, right, cache, objects)
    print("ok   both pools still accessible after each switch", flush=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--case", required=True, choices=("routing", "entries"))
    for name in ("server", "gateway", "runtime", "probe"):
        parser.add_argument("--" + name, type=Path, required=name != "probe")
    cluster = parser.add_mutually_exclusive_group(required=True)
    cluster.add_argument("--k3s", action="store_true")
    cluster.add_argument("--cluster-mock-image")
    parser.add_argument("--airgap-images", type=Path)
    embed = parser.add_mutually_exclusive_group(required=True)
    embed.add_argument("--embed-template", type=Path)
    embed.add_argument("--mock-image")
    parser.add_argument("--gateway-ip")
    parser.add_argument("--embed-forwarded", action="store_true",
                        help="bind the forwarded guest listeners to loopback, advertise --gateway-ip")
    args = parser.parse_args()
    if (args.embed_forwarded or args.gateway_ip) and not args.embed_template:
        parser.error("--embed-forwarded and --gateway-ip require --embed-template")
    if args.airgap_images and not args.k3s:
        parser.error("--airgap-images requires --k3s")
    if args.case == "entries" and not args.probe:
        parser.error("--case entries requires --probe")
    os.umask(0o077)
    revision = subprocess.check_output(["git", "rev-parse", "HEAD"], cwd=ROOT, text=True).strip()
    print(f"source={revision} case={args.case}", "K3s" if args.k3s else "cluster=simulation",
          "Embed" if args.embed_template else "embed=simulation", flush=True)
    for name in ("server", "gateway", "runtime", "probe"):
        file = getattr(args, name)
        if file:
            setattr(args, name, file.resolve(strict=True))
            print(name, hashlib.sha256(file.read_bytes()).hexdigest(), flush=True)
    with tempfile.TemporaryDirectory(prefix="grasp-v5-") as tmp, ExitStack() as stack:
        exercise(stack, Path(tmp), args)
    print("ok   scoped cleanup complete", flush=True)


if __name__ == "__main__":
    main()
