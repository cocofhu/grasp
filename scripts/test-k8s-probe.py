"""Offline contracts for the new-install pool and its test harness."""

from http.client import HTTPConnection
from http.server import ThreadingHTTPServer
import json
from pathlib import Path
import runpy
import threading
import unittest
from unittest.mock import Mock, call, patch

import yaml

from k8s_probe import A, B, FaultAPI, Pool, Request, check_inventory


class KubernetesSmokeTest(unittest.TestCase):
    def test_waits_for_registration_before_ready(self):
        smoke = runpy.run_path(str(Path(__file__).with_name("k8s-smoke.py")))
        kube = Mock(side_effect=["", "  ", "node/one", "node/one condition met"])
        with patch("k8s_probe.time.sleep"):
            smoke["wait_for_nodes"](kube)
        self.assertEqual(kube.call_args_list, [call("get", "nodes", "-o", "name")] * 3 + [
            call("wait", "--for=condition=Ready", "nodes", "--all", "--timeout=5m")])

    def test_deliver_before_removing_b(self):
        fixture = Mock()
        fixture.api.pending = True
        fixture.api.count = 1
        fixture.kube.return_value = "allocation awaiting confirmation"
        pool = Pool(fixture.kube, "guest", "node", fixture.api)
        pool.sql = fixture.sql
        pool.sql.side_effect = ["id|creating", "id|running"]
        pool.inventory = fixture.inventory
        pool.inventory.side_effect = [{"Secret": "s"}, {"Secret": "s", "Deployment": "d"}]
        pool.scale = fixture.scale
        pool.timeout(Mock())
        self.assertEqual([c[0] for c in fixture.mock_calls], [
            "kube", "sql", "inventory", "api.late", "scale", "sql", "inventory", "scale"])
        self.assertEqual(pool.scale.call_args_list, [call(1), call(2)])
        fixture.kube.assert_called_once_with("-n", "guest-system", "logs", B, "-c", "gateway")

    def test_rejected_late_request_is_fatal(self):
        api = Mock(count=1, pending=("POST", "/deployments", b"original", {}))
        api.lock = threading.Lock()
        api.forward.return_value = (401, "application/json", b"{}")
        with patch("k8s_probe.time.sleep"), self.assertRaisesRegex(RuntimeError, "returned 401"):
            FaultAPI.late(api)
        api.forward.assert_called_once()
        self.assertIsNone(api.pending)

    def test_installation(self):
        render = runpy.run_path(str(Path(__file__).with_name("k8s-smoke.py")))["manifests"]
        images = {product: product + ":test-revision" for product in ("grasp", "sandbox-gateway", "universal-sandbox")}
        objects = {(obj["kind"], obj["metadata"]["name"]): obj for file in ("stack", "rbac", "ingress")
                   for obj in render(file, "guest1", images)}
        self.assertNotIn("grasp-sandboxes", str(objects))
        self.assertNotIn("grasp-system", str(objects))
        self.assertEqual(objects["ClusterRole", "guest1-namespace"]["rules"][0]["resourceNames"], ["guest1"])
        self.assertFalse(objects["ServiceAccount", "default"]["automountServiceAccountToken"])
        self.assertEqual(objects["RoleBinding", "sandbox-gateway"]["subjects"][0]["namespace"], "guest1-system")
        cfg = yaml.safe_load(objects["ConfigMap", "sandbox-gateway-config"]["data"]["config.yaml"])
        self.assertEqual(cfg["kubernetes"]["namespace"], "guest1")
        self.assertTrue(cfg["kubernetes"]["inCluster"])
        self.assertEqual(cfg["kubernetes"]["image"], images["universal-sandbox"])
        self.assertFalse(cfg["orphanGC"]["enabled"])
        pod = objects["StatefulSet", "sandbox-gateway"]["spec"]
        self.assertEqual(pod["replicas"], 2)
        self.assertEqual(pod["updateStrategy"]["type"], "RollingUpdate")
        self.assertEqual(objects["Service", pod["serviceName"]]["spec"]["clusterIP"], "None")
        gateway, tls = pod["template"]["spec"]["containers"]
        self.assertEqual(gateway["image"], images["sandbox-gateway"])
        self.assertEqual(objects["Deployment", "grasp"]["spec"]["template"]["spec"]["containers"][0]["image"],
                         images["grasp"])
        server = objects["Deployment", "grasp"]["spec"]["template"]["spec"]["containers"][0]
        server_env = {v["name"]: v for v in server["env"]}
        self.assertEqual(server_env["GRASP_REDIS_URL"]["valueFrom"]["secretKeyRef"],
                         {"name": "grasp-secrets", "key": "server-redis-url"})
        env = {v["name"]: v for v in gateway["env"]}
        self.assertEqual(env["SBGW_REPLICA_ID"]["valueFrom"]["fieldRef"]["fieldPath"], "metadata.name")
        self.assertEqual(env["SBGW_REPLICA_ORIGINS"]["value"].split(","),
                         [f"{p}=https://{p}.gateway-peers.guest1-system.svc:8443" for p in (A, B)])
        self.assertEqual(env["SBGW_RUNNER_URL"]["value"], "wss://sandbox-gateway.guest1-system.svc:8444/runner")
        self.assertEqual(env["SBGW_BOOTSTRAP_URL"]["value"], "http://sandbox-gateway.guest1-system.svc:8091")
        self.assertEqual(env["SBGW_BOOTSTRAP_SOURCE"]["value"], "http://grasp:8092")
        self.assertEqual(env["SBGW_STATE_KEY"]["valueFrom"]["secretKeyRef"]["name"], "gateway-state")
        self.assertIn("@gateway-redis:6379", env["SBGW_REDIS_URL"]["value"])
        for probe in ("startupProbe", "livenessProbe"):
            self.assertEqual(gateway[probe]["httpGet"], {"path": "/healthz", "port": 8090})
        self.assertEqual(gateway["readinessProbe"]["httpGet"], {"path": "/readyz", "port": 8090})
        self.assertEqual(tls["readinessProbe"]["httpGet"]["port"], 8443)

    def test_unaccounted_resources_fail(self):
        item = {"kind": "Secret", "metadata": {"uid": "one", "labels": {
            "app.kubernetes.io/managed-by": "grasp-gateway-mine", "sandbox-gateway.io/id": "id"}}}
        self.assertEqual(check_inventory([item], "mine", "id", ["Secret"]), {"Secret": "one"})
        for items, owner, native in [([item, item], "mine", "id"), ([item], "other", "id"), ([item], "mine", "other")]:
            with self.assertRaises(RuntimeError):
                check_inventory(items, owner, native, ["Secret"])

    def test_late_dispatch(self):
        with ThreadingHTTPServer(("127.0.0.1", 0), Request) as api:
            api.target = "/apis/apps/v1/namespaces/v3/deployments"
            api.unavailable = False
            api.lock = threading.Lock()
            api.count = 0
            calls = []

            def dispatch(*request):
                calls.append(request)
                return 201, "application/json", b"{}"

            api.forward = dispatch
            threading.Thread(target=api.serve_forever, daemon=True).start()
            self.addCleanup(api.shutdown)
            conn = HTTPConnection(*api.server_address, timeout=5)
            self.addCleanup(conn.close)
            conn.request("POST", api.target + "?test=1", b"original")
            response = conn.getresponse()
            self.assertEqual(response.status, 504)
            self.assertEqual(json.loads(response.read())["reason"], "Timeout")
            self.assertEqual(calls, [])
            with patch("k8s_probe.time.sleep") as delay:
                FaultAPI.late(api)
                delay.assert_called_once_with(3)
                with self.assertRaises(RuntimeError):
                    FaultAPI.late(api)
            self.assertEqual(calls, [("POST", api.target + "?test=1", b"original", {})])


if __name__ == "__main__":
    unittest.main()
