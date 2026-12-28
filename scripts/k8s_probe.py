"""Faults and assertions for a disposable single-node Kubernetes pool."""

from collections import Counter
from contextlib import closing
from http.client import HTTPConnection, HTTPSConnection
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import ssl
import threading
import time
from urllib.parse import urlsplit


A, B = "sandbox-gateway-0", "sandbox-gateway-1"
KINDS = ("Deployment", "ReplicaSet", "Pod", "PersistentVolumeClaim", "Secret")


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def wait(description, read, timeout=120):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        result = read()
        if result:
            return result
        time.sleep(.5)
    raise RuntimeError("timed out waiting for " + description)


class FaultAPI(ThreadingHTTPServer):
    """Forward only to the new node, using the requesting Pod's own RBAC."""

    def __init__(self, bridge, node, ca, work, namespace):
        super().__init__((bridge, 0), Request)
        tls = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
        tls.load_cert_chain(work / "tls.crt", work / "tls.key")
        self.socket = tls.wrap_socket(self.socket, server_side=True)
        self.ca = ssl.create_default_context(cadata=ca)
        self.node = node
        self.target = f"/apis/apps/v1/namespaces/{namespace}/deployments"
        self.identity = "/api/v1/namespaces/" + namespace
        self.unavailable = False
        self.count = 0
        self.pending = None
        self.lock = threading.Lock()

    def forward(self, method, path, body, headers):
        with closing(HTTPSConnection(self.node, 6443, context=self.ca, timeout=30)) as conn:
            conn.request(method, path, body, headers)
            response = conn.getresponse()
            return response.status, response.getheader("Content-Type"), response.read()

    def late(self):
        # Exactly one dispatch. Its response is never delivered to a Gateway.
        with self.lock:
            require(self.count == 1 and self.pending, "missing or replayed Deployment create")
            original, self.pending = self.pending, None
        time.sleep(3)
        status, _, _ = self.forward(*original)
        require(status == 201, f"late create returned {status}")
        print("ok   original Deployment POST arrived after 504 while B was alive, HTTP 201 discarded", flush=True)


class Request(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass  # Never print API requests, credentials or bodies.

    def respond(self, status, content_type, body):
        self.send_response(status)
        self.send_header("Content-Type", content_type)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def fail(self, code, reason):
        self.respond(code, "application/json", json.dumps(dict(
            apiVersion="v1", kind="Status", status="Failure", reason=reason,
            message="isolated test fault", code=code)).encode())

    def proxy(self):
        api = self.server
        path = urlsplit(self.path).path
        if api.unavailable and path == api.identity:
            return self.fail(503, "ServiceUnavailable")
        body = self.rfile.read(int(self.headers.get("Content-Length", 0)))
        headers = {k: self.headers[k] for k in ("Authorization", "Content-Type", "Accept") if k in self.headers}
        request = self.command, self.path, body, headers
        if self.command == "POST" and path == api.target:
            with api.lock:
                api.count += 1
                if api.count == 1:
                    api.pending = request
                    return self.fail(504, "Timeout")
        self.respond(*api.forward(*request))

    do_GET = do_POST = do_PUT = do_DELETE = proxy


def check_inventory(items, owner, native, expected):
    """Count the entire private namespace, including unexpected orphan objects."""
    require(Counter(i["kind"] for i in items) == Counter(expected), "unexpected resource count")
    by_kind = {i["kind"]: i for i in items}
    for kind, item in by_kind.items():
        metadata = item["metadata"]
        labels = metadata["labels"]
        require(labels.get("app.kubernetes.io/managed-by") == "grasp-gateway-" + owner
                and labels.get("sandbox-gateway.io/id") == native and not metadata.get("deletionTimestamp"),
                f"foreign or deleting {kind}")
    if "Pod" in by_kind:
        pod, pvc = by_kind["Pod"], by_kind["PersistentVolumeClaim"]
        for child, parent in (("Pod", "ReplicaSet"), ("ReplicaSet", "Deployment")):
            require(any(ref["uid"] == by_kind[parent]["metadata"]["uid"] and ref.get("controller")
                        for ref in by_kind[child]["metadata"]["ownerReferences"]), "broken ownership chain")
        require(pod["status"]["phase"] == "Running" and pvc["status"]["phase"] == "Bound"
                and any(v.get("persistentVolumeClaim", {}).get("claimName") == pvc["metadata"]["name"]
                        for v in pod["spec"]["volumes"]), "wrong workspace volume")
        require(any(e.get("secretRef", {}).get("name") == by_kind["Secret"]["metadata"]["name"]
                    for e in pod["spec"]["containers"][0]["envFrom"]), "wrong environment Secret")
        require(not any("projected" in v for v in pod["spec"]["volumes"]), "unexpected API token mount")
    return {k: v["metadata"]["uid"] for k, v in by_kind.items()}


class Pool:
    def __init__(self, kubectl, namespace, node, api):
        self.kube, self.namespace, self.node, self.api = kubectl, namespace, node, api
        self.system = namespace + "-system"
        self.control = lambda *args: kubectl("-n", self.system, *args)

    def sql(self, query):
        return self.control("exec", "grasp-postgres-0", "--", "psql", "-U", "postgres",
                            "-d", "grasp_gateway", "-Atqc", query).strip()

    def inventory(self, expected):
        items = json.loads(self.kube("-n", self.namespace, "get", "deploy,rs,pod,pvc,secret", "-o", "json"))["items"]
        ids = check_inventory(items, self.owner, self.native, expected)
        print("ok  ", self.namespace, self.native, " ".join(k + "=" + v[:8] for k, v in ids.items()) or "empty", flush=True)
        return ids

    def empty(self):
        def gone():
            if self.kube("-n", self.namespace, "get", "deploy,rs,pod,pvc,secret", "-o", "name").strip():
                return False
            pvs = json.loads(self.kube("get", "pv", "-o", "json"))["items"]
            return not any(p["spec"].get("claimRef", {}).get("namespace") == self.namespace for p in pvs)

        wait("all workload objects and their PVs to disappear", gone)
        self.inventory(())
        require(self.sentinel == self.control("get", "secret", "unrelated", "-o", "jsonpath={.metadata.uid}"),
                "unrelated Secret disappeared or changed")

    def lease(self, replica, binding):
        def current():
            key = f"gateway:{self.owner}:runner:cluster:{self.native}"
            raw = self.control("exec", "deployment/gateway-redis", "--", "redis-cli", "--raw", "get", key)
            if not raw.strip():
                return False
            lease = json.loads(raw)
            return (lease["instance"] == self.native and lease["pool"] == "cluster" and lease["binding"] == binding
                    and lease["owner"].startswith(replica + ".") and lease["connection"])

        return wait("matching online lease at " + replica, current, 60)

    def pin(self, replica):
        patch = {"spec": {"selector": {"statefulset.kubernetes.io/pod-name": replica}}}
        self.control("patch", "svc", "sandbox-gateway", "-p", json.dumps(patch))
        wait("registration endpoint " + replica, lambda: self.control(
            "get", "endpoints", "sandbox-gateway", "-o", "jsonpath={.subsets[*].addresses[*].targetRef.name}") == replica)

    def scale(self, n):
        self.control("scale", "statefulset/sandbox-gateway", "--replicas=" + str(n))
        if n == 1:
            self.control("wait", "--for=delete", "pod/" + B, "--timeout=90s")
        self.rollout()

    def rollout(self):
        self.control("rollout", "status", "statefulset/sandbox-gateway", "--timeout=5m")

    def probes(self):
        self.owner = self.sql("select installation_id from gateway_bootstrap where complete")
        require(self.owner and self.sql("select count(*) from sandboxes") == "0", "expected new installation")
        self.sentinel = self.control("get", "secret", "unrelated", "-o", "jsonpath={.metadata.uid}")
        for unavailable in (True, False):
            self.api.unavailable = unavailable
            for port in (30090, 30091):
                for path in ("/healthz", "/readyz"):
                    with closing(HTTPConnection(self.node, port, timeout=5)) as conn:
                        conn.request("GET", path)
                        response = conn.getresponse()
                        require(response.status == (503 if unavailable and path == "/readyz" else 200),
                                f"unexpected {path} response {response.status}")
                        if path == "/healthz":
                            require(json.loads(response.read())["driver"] == "kubernetes", "wrong driver")
        print("ok   both replicas fail readiness on lost namespace identity, health remains available", flush=True)
        self.pin(A)

    def timeout(self, process):
        wait("injected 504", lambda: self.api.pending or process.poll() is not None, 480)
        require(self.api.pending, "live test exited before injection")
        wait("durable pending result on B", lambda: "allocation awaiting confirmation" in
             self.control("logs", B, "-c", "gateway"))
        row = self.sql("select id,status from sandboxes").split("|")
        require(len(row) == 2 and row[1] == "creating", "expected one creating allocation")
        self.native = row[0]
        self.prerequisites = self.inventory(("PersistentVolumeClaim", "Secret"))
        # The request carries B's projected ServiceAccount token. Deliver it
        # exactly once before deleting B, and never send its 201 back to B.
        self.api.late()
        self.scale(1)
        wait("A to recover the original allocation", lambda: self.sql(
            "select id,status from sandboxes") == self.native + "|running", 480)
        self.recovered = self.inventory(KINDS)
        require(self.api.count == 1 and self.prerequisites.items() <= self.recovered.items(),
                "late create replaced prerequisites or was replayed")
        self.scale(2)

    def exercise(self, phase, native, binding):
        require(native == self.native, "logical allocation changed")
        if phase == "released":
            self.empty()
            require(self.sql("select workload_released from sandboxes") == "t", "workload retained")
            self.pin(A)
            self.scale(1)
            return
        ids = self.inventory(KINDS)
        require(self.sql("select id from sandboxes") == native, "expected exactly one allocation")
        if phase == "created":
            require(self.api.count == 1 and self.prerequisites.items() <= ids.items(), "initial create was replayed")
            require(self.recovered == ids, "restarting B replaced the late workload")
            self.initial, self.binding = ids, binding
            self.connection = self.lease(A, binding)
            self.pin(B)
            self.control("exec", A, "-c", "gateway", "--", "sh", "-c", "kill -TERM 1")
            wait("normal exit of A", lambda: self.control("get", "pod", A, "-o",
                 "jsonpath={.status.containerStatuses[?(@.name=='gateway')].lastState.terminated.exitCode}") == "0")
            require(self.lease(B, binding) != self.connection, "stale Runner connection")
        elif phase == "taken":
            require(binding == self.binding and ids == self.initial, "takeover replaced the workload")
            self.lease(B, binding)
            self.rollout()
        elif phase == "restored":
            require(self.api.count == 2 and self.binding != binding
                    and all(ids[k] != self.initial[k] for k in KINDS), "cold resume reused the old generation")
            self.cold, self.binding = ids, binding
            previous = self.lease(A, binding)
            self.scale(2)
            self.pin(B)
            self.control("rollout", "restart", "statefulset/sandbox-gateway")
            self.rollout()
            require(self.lease(B, binding) != previous, "stale lease after rollout")
        elif phase == "online":
            require(self.cold == ids and self.binding == binding, "rollout changed the restored workload")
            self.lease(B, binding)
        print("ok  ", phase, "lease and allocation", flush=True)
