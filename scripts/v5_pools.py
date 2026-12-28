"""Owned V3/V4 fixtures for V5. Neither mode accepts an existing Gateway."""

import base64
import json
from pathlib import Path
import runpy
import secrets
import socket
from types import SimpleNamespace

import requests

from backend_probe import TestPostgres, free_port
from e2b_drill import require
from k8s_probe import A, B, KINDS, Pool, wait

E2B = SimpleNamespace(**runpy.run_path(str(Path(__file__).with_name("e2b-recovery-smoke.py"))))


class Gateway:
    native = binding = None

    def __init__(self, name, source):
        self.name, self.source = name, source
        self.key = "GRASP_V5_" + name.upper()

    def config(self):
        return dict(id=self.name, control_url="http://" + self.control, api_key_env=self.key)

    def request(self, address, method="GET", suffix="", expected=(200,)):
        url = "http://" + address + "/api/v1/sandboxes" + suffix
        res = requests.request(method, url, timeout=180, allow_redirects=False,
                               headers={"Authorization": "Bearer " + self.secret})
        require(res.status_code in expected, f"{self.name} {method} HTTP {res.status_code}")
        if res.status_code == 200 and method == "GET":
            return res.json()

    def empty(self):
        require(not self.sql("select id from sandboxes"), self.name + " has allocations")

    def observe(self, entry, project):
        native = self.sql("select id from sandboxes")
        require(native and (self.native is None or native == self.native), "allocation changed")
        name = "gw_" + self.name + "_" + base64.urlsafe_b64encode(native.encode()).decode().rstrip("=")
        require(entry.allocation(project) == name, self.name + " wrong project binding")
        self.native = native
        for addr in self.peers:
            row = self.request(addr, suffix="/" + native)
            require(row["id"] == native and row["status"] == "running" and row["runnerOnline"]
                    and row["runtimeBinding"] and self.binding in (None, row["runtimeBinding"]),
                    self.name + " lost its live binding")
            self.binding = row["runtimeBinding"]
        self.inventory()
        print(f"ok   {self.name} binding={self.binding[:12]} replicas={len(self.peers)}", flush=True)

    def release(self, native):
        if native:
            current = self.sql("select id from sandboxes")
            require(current in ("", native), self.name + " refuses foreign cleanup")
            if current:
                self.request(self.cleanup_addr, "DELETE", "/" + native, (200, 204))
        self.empty()


class Embed(Gateway):
    def __init__(self, stack, args, work, name, source, settings):
        super().__init__(name, source)
        key, address, api, proxy, profile = settings
        self.fault = E2B.Fault(api, key, "none", profile["templateID"])
        common, self.procs, controls, self.control, _, self.sql = E2B.start_pool(
            stack, work, TestPostgres(), self.fault, args.gateway, name, key, address, proxy, profile, source,
            forwarded=name == "embed" and args.embed_forwarded)
        self.secret, self.peers = common["SBGW_API_KEYS"], list(controls.values())
        self.cleanup_addr = controls["a"]
        self.empty()
        stack.callback(self.cleanup)

    def inventory(self):
        require(self.fault.allocation == self.native and not self.fault.failure, "wrong E2B allocation")
        self.fault.inventory("running")

    def switch(self):
        self.procs["b"].kill()
        self.procs["b"].wait(timeout=10)
        self.peers = [self.cleanup_addr]
        wait("control B to A", lambda: E2B.ready("http://" + self.control, self.procs["a"]), 30)

    def cleanup(self):
        self.release(self.fault.allocation)
        self.fault.inventory()
        require(self.sql("select count(*) from gateway_state where name like 'e2b/%'") == "0",
                "E2B journal retained")
        changes = [v for v in self.fault.calls if v != "timeout"]
        require(not self.fault.failure and changes == (["create", "delete"] if self.fault.allocation else []),
                "unexpected E2B provider writes")
        print(f"ok   {self.name} allocations, guests and journals empty", flush=True)


class Kubernetes(Gateway):
    def __init__(self, stack, work, args):
        fixture = SimpleNamespace(**runpy.run_path(str(Path(__file__).with_name("k8s-smoke.py"))))
        tag = "v5-" + secrets.token_hex(6)
        images, _ = fixture.build(stack, work, tag, "universal-sandbox:" + tag, gateway=args.gateway)
        kube, bridge, node = fixture.cluster(stack, work, tag, args.airgap_images)
        pool = self.pool = Pool(kube, tag, node, None)
        pool.native = None
        fixture.tls(work, pool.system, bridge)
        with socket.socket() as sock:
            sock.bind((bridge, 0))
            super().__init__("cluster", "%s:%d" % sock.getsockname())
        self.secret, _ = fixture.install(pool, images, work, self.source, None)
        self.sql = pool.sql
        pool.owner = self.sql("select installation_id from gateway_bootstrap where complete")
        pool.sentinel = pool.control("get", "secret", "unrelated", "-o", "jsonpath={.metadata.uid}")
        require(pool.owner and pool.sentinel, "missing private K3s identity")
        pool.pin(A)
        self.peers = [node + ":30090", node + ":30091"]
        self.control, self.cleanup_addr = self.peers
        self.empty()
        self.objects = None
        stack.callback(self.cleanup)

    def inventory(self):
        pool = self.pool
        pool.native = self.native
        ids = pool.inventory(KINDS)
        if self.objects is None:
            self.objects = ids
            self.connection = pool.lease(A, self.binding)
        require(self.objects == ids, "K3s changed workload UIDs")

    def switch(self):
        pool = self.pool
        pool.pin(B)
        pool.control("patch", "svc", "test-a", "-p", json.dumps(
            {"spec": {"selector": {"statefulset.kubernetes.io/pod-name": B}}}))
        wait("K3s control B", lambda: pool.control("get", "endpoints", "test-a", "-o",
             "jsonpath={.subsets[*].addresses[*].targetRef.name}") == B)
        pool.control("delete", "pod", A, "--timeout=90s")
        require(pool.lease(B, self.binding) != self.connection, "K3s reused old connection")
        self.peers = [self.cleanup_addr]

    def cleanup(self):
        self.release(self.native)
        self.pool.empty()


def open_pools(stack, work, args, embed_settings):
    cluster, embed = work / "cluster", work / "embed"
    cluster.mkdir()
    embed.mkdir()
    if args.k3s:
        first = Kubernetes(stack, cluster, args)
    else:
        settings = E2B.settings(stack, SimpleNamespace(mock_image=args.cluster_mock_image))
        first = Embed(stack, args, cluster, "cluster", local_address(), settings)
    source = first.source if args.case == "routing" else local_address()
    return first, Embed(stack, args, embed, "embed", source, embed_settings)


def local_address():
    return f"127.0.0.1:{free_port()}"
