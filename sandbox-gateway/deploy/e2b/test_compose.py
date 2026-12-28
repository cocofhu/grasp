"""Render both E2B topologies without starting containers or reading local secrets."""

import json
import os
from pathlib import Path
import subprocess
import unittest


class ComposeTest(unittest.TestCase):
    def render(self, *flags, **extra):
        root = Path(__file__).resolve().parents[3]
        values = dict(GRASP_GATEWAY_SECRET="pool-key", GRASP_SECRETS_KEY="master-key",
                      GRASP_REDIS_URL="redis://server-cache.invalid/0",
                      SBGW_STATE_KEY="journal-key", SBGW_REDIS_URL="redis://cache.invalid/0",
                      SBGW_RUNNER_URL="wss://pool.invalid/runner", SBGW_BOOTSTRAP_URL="https://pool.invalid",
                      GRASP_CONFIG="/config/grasp.yaml", E2B_GATEWAY_CONFIG="/config/gateway.yaml",
                      E2B_API_KEY="provider-key", GRASP_PUBLIC_ADVERTISE="https://grasp.invalid",
                      GRASP_MCP_ADVERTISE="https://callback.invalid", GRASP_SSH_SECRETS_DIR="/config/keys",
                      GRASP_STORAGE_S3_BUCKET="private", GRASP_STORAGE_S3_ENDPOINT="http://storage.invalid",
                      GRASP_PG_GATEWAY_PASSWORD="gateway-password", GRASP_PG_SERVER_PASSWORD="server-password")
        output = subprocess.check_output(
            ["docker", "compose", "--env-file", "/dev/null", "-f", "compose.e2b.yaml", *flags,
             "config", "--format", "json"], cwd=root, env={"PATH": os.environ["PATH"], **values, **extra})
        return json.loads(output)["services"]

    def test_single(self):
        services = self.render()
        self.assertEqual(set(services), {"postgres", "gateway", "server"})
        gateway = services["gateway"]["environment"]
        self.assertFalse(gateway["SBGW_REPLICA_ID"] or gateway["SBGW_REPLICA_ORIGINS"])
        self.assertEqual(gateway["SBGW_DB_DRIVER"], "postgres")
        self.assertNotIn("SBGW_E2B_STATE_DIR", gateway)
        server = services["server"]
        self.assertEqual(server["environment"]["GRASP_REDIS_URL"], "redis://server-cache.invalid/0")
        self.assertIn(("/run/grasp-keys", True), [(v["target"], v["read_only"]) for v in server["volumes"]])
        self.assertEqual(server["environment"]["GRASP_STORAGE_S3_BUCKET"], "private")
        self.assertNotIn("provider-key", json.dumps(server))
        self.assertNotIn("journal-key", json.dumps(server))

    def test_replicas(self):
        origins = "a=https://a.invalid,b=https://b.invalid"
        services = self.render("--profile", "replicas", SBGW_REPLICA_ID="a", SBGW_REPLICA_ORIGINS=origins,
                               E2B_SANDBOX_URL="http://private.invalid", E2B_API_URL="http://api.invalid")
        peers = []
        listeners = set()
        for name, identity in (("gateway", "a"), ("gateway-b", "b")):
            service = services[name]
            self.assertIn("postgres", service["depends_on"])
            env = service["environment"]
            self.assertEqual(env.pop("SBGW_REPLICA_ID"), identity)
            self.assertEqual(env["SBGW_REPLICA_ORIGINS"], origins)
            self.assertEqual(env["SBGW_E2B_SANDBOX_URL"], "http://private.invalid")
            self.assertEqual(service["healthcheck"]["test"][-1], "http://" + env["SBGW_CONTROL_ADDR"] + "/readyz")
            for port in ("CONTROL", "RUNNER", "BOOTSTRAP"):
                listeners.add(env.pop(f"SBGW_{port}_ADDR"))
            peers.append(env)
        self.assertEqual(len(listeners), 6)
        self.assertEqual(*peers)
