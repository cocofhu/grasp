"""Offline negative controls for V5. No host credentials or services required."""

import hashlib
from io import BytesIO
from pathlib import Path
import runpy
import subprocess
from tempfile import TemporaryDirectory
from types import SimpleNamespace
import unittest
from unittest.mock import Mock, patch

import yaml

from v5_entries import check_bucket, check_cache, check_database, check_http, probe_turn
from v5_pools import E2B, Gateway


MARKERS = {"alpha": "a" * 64, "beta": "b" * 64}


def entry(name):
    return SimpleNamespace(session=name, sibling=name + "-sibling", target=name + "-target", project=name + "-project",
                           artifact=name + "-artifact", marker=MARKERS[name], pool=SimpleNamespace(key="test", secret="test"),
                           entry=SimpleNamespace(identity=name, db=name, sql=Mock(return_value=f"{name}|{name}|f"),
                               url="http://127.0.0.1:1", work=".", config="test", env={"GRASP_REDIS_URL": ""},
                               session=Mock(), settings={"server": {"mcp_advertise": "http://127.0.0.1:2"}}))


class IsolationTests(unittest.TestCase):
    def test_forwarded_guest_endpoints(self):
        api = Mock()
        api.get.return_value.json.return_value = {"driver": "e2b", "version": 2}
        with TemporaryDirectory() as tmp, patch.dict(E2B.pool.__globals__, requests=api, launch=Mock(),
                ready=Mock(return_value=True), docker=Mock(), subprocess=Mock()):
            root = Path(tmp)
            for name in ("ca.crt", "tls.key"):
                (root / name).write_text("fixture")
            env = {"SBGW_API_KEYS": "fixture"}
            E2B.pool(Mock(), root, "10.20.30.40", env, "gateway", "127.0.0.1:9090", forwarded=True)
            proxy = (root / "edge/haproxy.cfg").read_text()
        self.assertIn("bind 127.0.0.1:18443 ssl", proxy)
        self.assertIn("bind 127.0.0.1:18091", proxy)
        self.assertNotIn("10.20.30.40", proxy)
        self.assertEqual(env["SBGW_RUNNER_URL"], "wss://10.20.30.40:18443/runner")
        self.assertEqual(env["SBGW_BOOTSTRAP_URL"], "http://10.20.30.40:18091")
        self.assertEqual(env["SBGW_BOOTSTRAP_SOURCE"], "http://127.0.0.1:9090")

    def test_k3s_uses_host_server_and_in_cluster_client(self):
        install = runpy.run_path(str(Path(__file__).with_name("k8s-smoke.py")))["install"]
        docs = {}

        def kubectl(*args, data=None):
            if args[:4] == ("auth", "can-i", "get", "secrets") and "test-system" in args:
                raise subprocess.CalledProcessError(1, "kubectl", output="no")
            if data and "--dry-run=server" not in args:
                for item in yaml.safe_load_all(data):
                    docs[item["kind"], item["metadata"]["name"]] = item
            return "yes"

        pool = Mock(namespace="test", system="test-system", api=None, kube=kubectl)
        images = {"sandbox-gateway": "gateway:v5", "universal-sandbox": "guest:v5"}
        with TemporaryDirectory() as tmp, patch.dict(install.__globals__, run=Mock()):
            root = Path(tmp)
            for name in ("tls.crt", "tls.key", "gateway-key", "sandbox-key"):
                (root / name).write_text("fixture")
            install(pool, images, root, "172.18.0.1:12345", None)
        self.assertNotIn(("Deployment", "grasp"), docs)
        self.assertNotIn(("Service", "test-server"), docs)
        self.assertNotIn(("Secret", "grasp-object-store"), docs)
        cfg = docs["ConfigMap", "sandbox-gateway-config"]["data"]
        self.assertNotIn("probe", cfg)
        kube = yaml.safe_load(cfg["config.yaml"])["kubernetes"]
        self.assertTrue(kube["inCluster"])
        self.assertEqual(kube["image"], images["universal-sandbox"])
        gw = docs["StatefulSet", "sandbox-gateway"]["spec"]["template"]["spec"]["containers"][0]
        self.assertEqual(gw["image"], images["sandbox-gateway"])
        self.assertIn(dict(name="SBGW_BOOTSTRAP_SOURCE", value="http://172.18.0.1:12345"), gw["env"])
        for side, port in (("a", 30090), ("b", 30091)):
            self.assertEqual(docs["Service", "test-" + side]["spec"]["ports"][0]["nodePort"], port)

    def test_marker_ownership(self):
        data = {}
        for owner, marker in MARKERS.items():
            data[owner + "/installation"] = ("grasp/" + owner).encode()
            digest = hashlib.sha256(marker.encode()).hexdigest()
            data[f"{owner}/payloads/sha256/{digest[:2]}/{digest}"] = marker.encode()
            data[owner + "/bootstrap/sha256/123/" + hashlib.sha256(b"runtime").hexdigest()] = b"runtime"
        client = Mock()
        client.get_paginator.return_value.paginate.side_effect = lambda **_: [
            {"Contents": [{"Key": key}]} for key in data]
        client.get_object.side_effect = lambda Key, **_: {"Body": BytesIO(data[Key])}
        check_bucket(client, MARKERS)
        first = next(k for k in data if k.startswith("alpha/payloads/"))
        for change in ({"alpha/installation": b"grasp/beta"}, {"third/installation": b"grasp/third"},
                       {first: b"corrupt"}, {first.replace("alpha/", "beta/"): data[first]},
                       {"alpha/payloads/sha256/00/" + first.split("/")[-1]: data[first]}):
            with patch.dict(data, change), self.assertRaises(RuntimeError):
                check_bucket(client, MARKERS)
        data[first.replace("payloads", "attachments")] = data.pop(first)
        with self.assertRaises(RuntimeError):
            check_bucket(client, MARKERS)

    def test_cache_requires_two_real_hashes(self):
        cache = Mock()
        channels = [b"grasp:alpha:conversation", b"grasp:beta:conversation"]
        keys = {c + b":delta:djUtc2Vzc2lvbg:djUtdHVybg": marker.encode()
                for c, marker in zip(channels, MARKERS.values())}
        cache.pubsub_channels.return_value = channels
        cache.scan_iter.return_value = list(keys)
        cache.hgetall.side_effect = lambda k: {b"1": keys[k]}
        cache.ttl.return_value = 600
        check_cache(cache, MARKERS)
        for method, bad in (("pubsub_channels", channels[:1]), ("scan_iter", []),
                            ("scan_iter", [*keys, b"unscoped"]), ("ttl", -1)):
            with patch.object(cache, method, return_value=bad), self.assertRaises(RuntimeError):
                check_cache(cache, MARKERS)
        with self.assertRaises(RuntimeError):
            check_cache(cache, dict(alpha=MARKERS["beta"], beta=MARKERS["alpha"]))

    def test_permissions_and_http_controls(self):
        a, b = entry("alpha"), entry("beta")
        check_database(a.entry, b.entry)
        a.entry.sql.return_value = "alpha|alpha|t"
        with self.assertRaises(RuntimeError):
            check_database(a.entry, b.entry)
        responses = {"/api/projects": {"projects": [{"id": a.project, "name": "Twin"}]},
                     "/api/conversations/alpha": {"id": a.session, "projectId": a.project},
                     "/api/conversations/alpha-target": {"id": a.target, "projectId": a.project},
                     "/api/conversations/alpha-sibling": {"id": a.sibling, "projectId": a.project},
                     "/api/conversations/alpha-sibling/messages": {"messages": [{"content": a.marker}]},
                     "/api/conversations/alpha-target/messages": {"messages": [{"content": a.marker}]},
                     "/api/conversations/alpha-target/artifacts": [{"id": a.artifact, "name": "twin.txt"}],
                     "/api/conversations/alpha-sibling/artifacts": [{"id": a.artifact, "name": "twin.txt"}],
                     "/api/conversations/alpha/artifacts": [{"id": a.artifact, "name": "twin.txt"}],
                     "/api/artifacts/alpha-artifact/raw?revision=1": a.marker.encode()}
        def call(path, body=None, expected=(200,), raw=False):
            if path == "/api/conversations":
                self.assertEqual(body["projectId"], b.project)
                self.assertEqual(expected, (403, 404))
                return
            self.assertEqual(expected, (403, 404) if "beta" in path else (200,))
            return responses.get(path)
        a.entry.call = call
        a.entry.session.get.return_value.status_code = 401
        check_http(a, b)
        for route, value in (("/api/conversations/alpha/artifacts", []),
                             ("/api/conversations/alpha-target/artifacts", [{"id": b.artifact}]),
                             ("/api/conversations/alpha-sibling/artifacts", []),
                             ("/api/conversations/alpha-target/messages", {"messages": []}),
                             ("/api/conversations/alpha-target/messages", {"messages": [{"content": a.marker}] * 2}),
                             ("/api/conversations/alpha-sibling/messages", {"messages": [{"content": b.marker}]}),
                             ("/api/conversations/alpha-sibling/messages", {"messages": [{"content": a.marker}] * 2}),
                             ("/api/artifacts/alpha-artifact/raw?revision=1", b.marker.encode())):
            with patch.dict(responses, {route: value}), self.assertRaises(RuntimeError):
                check_http(a, b)
        a.entry.session.get.return_value.status_code = 200
        with self.assertRaises(RuntimeError):
            check_http(a, b)

    @patch("v5_entries.subprocess.run")
    def test_skipped_probe_and_changed_side_chat_fail(self, process):
        a, b = entry("alpha"), entry("beta")
        result = process.return_value
        result.returncode = 0
        passed = "--- PASS: TestLiveEntryIsolation (1s)"
        for output in ("PASS", "--- SKIP: TestLiveEntryIsolation", passed, "V5 target other\n" + passed):
            result.stdout = output
            with self.assertRaises(RuntimeError):
                probe_turn("probe", a, b)
        result.stdout = "V5 target alpha-target\n" + passed
        probe_turn("probe", a, b)

    def test_cleanup_only_deletes_confirmed_allocation(self):
        pool = Gateway("cluster", "source")
        pool.sql, pool.request, pool.cleanup_addr = Mock(), Mock(), "b"
        for value in ("foreign", "owned\nforeign"):
            pool.sql.return_value = value
            with self.assertRaises(RuntimeError):
                pool.release("owned")
        pool.request.assert_not_called()
        pool.sql.side_effect = ["owned", ""]
        pool.release("owned")
        pool.request.assert_called_once_with("b", "DELETE", "/owned", (200, 204))


if __name__ == "__main__":
    unittest.main()
