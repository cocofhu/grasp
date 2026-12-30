"""Offline contract regressions. The profile smoke still performs the real launches."""
import json
import os
from pathlib import Path
import secrets
import subprocess
from tempfile import TemporaryDirectory
import unittest
from unittest.mock import Mock, patch

from backend_probe import ROOT, gateway_fixture, server_ports, write_config
from startup_probe import LEGACY, check_build, check_delivery, sha


class StartupContracts(unittest.TestCase):
    @patch("backend_probe.configure_storage")
    def test_replica_listeners(self, _storage):
        pool = {"SBGW_POOL_ID": "test", "SBGW_RUNNER_ADDR": "172.17.0.1:18443",
                "SBGW_CONTROL_ADDR": "127.0.0.1:8090", "SBGW_BOOTSTRAP_ADDR": "172.17.0.1:8091",
                "SBGW_BOOTSTRAP_SOURCE": "http://127.0.0.1:8092"}
        # The kernel can return a previously selected port until the processes bind it.
        candidates = [18443, 8090, 8091, 8092, 8100, 8100, 8101, 8101, 8102, 8100, 8103, 8103, 8104]
        with TemporaryDirectory() as directory, patch("backend_probe.free_port", side_effect=candidates):
            ports = server_ports(pool)
            for name, public, mcp in [("first", 8100, 8101), ("second", 8102, 8103)]:
                root = Path(directory) / name
                root.mkdir()
                config, url = write_config(root, next(ports), mcp_port=next(ports),
                                           database={"driver": "postgres"}, gateway=pool, cluster=True)
                server = json.loads(config.read_text())["server"]
                self.assertEqual(url, f"http://127.0.0.1:{public}")
                self.assertEqual(server["port"], public)
                self.assertEqual(server["public_advertise"], url)
                self.assertEqual(server["mcp_listen"], f"127.0.0.1:{mcp}")
                self.assertEqual(server["mcp_advertise"], f"http://127.0.0.1:{mcp}")
            self.assertEqual(next(ports), 8104)

    def test_expanded_compose(self):
        env = {"PATH": os.environ["PATH"], "HOME": os.environ["HOME"], "HOST_REPO_DIR": str(ROOT),
               "GRASP_GATEWAY_SECRET": secrets.token_hex(32), "GRASP_GITHUB_OAUTH_CLIENT_ID": "test-client"}
        for file, server in [("compose.release.yaml", "grasp"), ("docker-compose.yml", "server")]:
            with self.subTest(file=file):
                data = subprocess.check_output(
                    ["docker", "compose", "--env-file", "/dev/null", "-p", "probe", "-f", file,
                     "config", "--format", "json"], cwd=ROOT, env=env)
                services = json.loads(data)["services"]
                gateway = services["gateway"]
                pool = gateway["environment"]
                app = services[server]["environment"]
                self.assertEqual(services[server]["depends_on"]["gateway"]["condition"], "service_healthy")
                self.assertEqual(services[server]["depends_on"]["server-redis"]["condition"], "service_healthy")
                self.assertEqual(app["GRASP_REDIS_URL"], "unix:///run/server-redis/redis.sock")
                self.assertEqual(app["GRASP_GITHUB_OAUTH_CLIENT_ID"], env["GRASP_GITHUB_OAUTH_CLIENT_ID"])
                self.assertIn("/run/server-redis", [v["target"] for v in services[server]["volumes"]])
                self.assertNotIn("ports", services["server-redis"])
                self.assertFalse(LEGACY.intersection(pool.keys() | app.keys()))
                self.assertEqual(json.loads(app["GRASP_SANDBOX_POOLS"]), [{
                    "id": pool["SBGW_POOL_ID"], "control_url": "http://" + pool["SBGW_CONTROL_ADDR"],
                    "api_key_env": "GRASP_GATEWAY_SECRET",
                }])
                self.assertEqual(pool["SBGW_BOOTSTRAP_SOURCE"], "http://" + app["GRASP_BOOTSTRAP_ADDR"])
                self.assertEqual(pool["SBGW_BOOTSTRAP_URL"], "http://host.docker.internal:8091")
                self.assertEqual(pool["SBGW_RUNNER_URL"], "wss://host.docker.internal:18443/runner")
                self.assertEqual(gateway["healthcheck"]["test"][-1], "http://" + pool["SBGW_CONTROL_ADDR"] + "/readyz")
                if server == "grasp":
                    refs = [gateway["image"], pool["SBGW_DOCKER_IMAGE"], services[server]["image"]]
                    self.assertEqual(len({ref.rsplit(":", 1)[1] for ref in refs}), 1)

    def test_fresh_product_images(self):
        env = {"PATH": os.environ["PATH"], "HOME": os.environ["HOME"],
               "GRASP_GATEWAY_SECRET": secrets.token_hex(32), "GIT_COMMIT": "abcdef1"}
        command = ["docker", "compose", "-p", "fresh", "--env-file", ".env.example",
                   "--profile", "local-s3", "-f", "compose.release.yaml"]

        def expand(*extra):
            data = subprocess.check_output([*command, *extra, "config", "--format", "json"], cwd=ROOT, env=env)
            return json.loads(data)["services"]

        stack = expand()
        build = expand("-f", "compose.build.yaml", "--profile", "build")
        self.assertEqual(stack["grasp"]["environment"]["GRASP_GITHUB_OAUTH_CLIENT_ID"], "")
        self.assertNotIn("sandbox", stack)
        for name, context in [("grasp", "."), ("gateway", "sandbox-gateway"), ("sandbox", "sandbox-gateway/sandbox")]:
            self.assertEqual(Path(build[name]["build"]["context"]), ROOT / context)
            self.assertEqual(build[name]["image"], f"fresh-{name}:abcdef1")
            if name != "sandbox":
                self.assertEqual(stack[name]["image"], build[name]["image"])
        self.assertEqual(build["grasp"]["build"]["dockerfile"], "deploy/grasp/Dockerfile")
        self.assertEqual(build["sandbox"]["build"]["args"]["AGENT_PROVIDERS"], "all")
        self.assertEqual(stack["gateway"]["environment"]["SBGW_DOCKER_IMAGE"], build["sandbox"]["image"])
        for service, dependency, condition in [
            ("gateway", "postgres", "service_healthy"), ("gateway", "gateway-redis", "service_healthy"),
            ("grasp", "postgres", "service_healthy"), ("grasp", "create-bucket", "service_completed_successfully"),
            ("create-bucket", "object-store", "service_healthy"),
        ]:
            self.assertEqual(stack[service]["depends_on"][dependency]["condition"], condition)
        for service, target in [("postgres", "/var/lib/postgresql/data"), ("object-store", "/data"),
                                ("grasp", "/run/grasp-keys"), ("gateway", "/runner-tls")]:
            mount, = [v for v in stack[service]["volumes"] if v["target"] == target]
            self.assertEqual(Path(mount["source"]).parent, ROOT / ".localdata")
        env.update(GRASP_IMAGE="server:custom", SANDBOX_GATEWAY_IMAGE="gateway:custom", SANDBOX_IMAGE="sandbox:custom")
        explicit = expand()
        self.assertEqual(explicit["grasp"]["image"], "server:custom")
        self.assertEqual(explicit["gateway"]["image"], "gateway:custom")
        self.assertEqual(explicit["gateway"]["environment"]["SBGW_DOCKER_IMAGE"], "sandbox:custom")

    def test_missing_bundle(self):
        with TemporaryDirectory() as directory:
            product = Path(directory)
            (product / "grasp").write_bytes(b"server")
            (product / "profile.json").write_text(json.dumps({"Files": {"grasp": sha(b"server")}}))
            with self.assertRaisesRegex(RuntimeError, "runtime bundle missing"):
                check_build(product, product, "revision")

    def test_wrong_pool_and_http_200_without_bundle(self):
        pool = {"SBGW_POOL_ID": "test", "SBGW_BOOTSTRAP_URL": "http://sandbox:8091",
                "SBGW_RUNNER_URL": "wss://sandbox:18443/runner"}
        path = "/bootstrap/guest/full/" + sha(b"manifest")
        env = {"GRASP_RUNNER_INSTANCE": "guest", "GRASP_RUNNER_POOL": "test",
               "GRASP_RUNNER_GATEWAY": pool["SBGW_RUNNER_URL"],
               "GRASP_RUNTIME_URL": pool["SBGW_BOOTSTRAP_URL"] + path}
        requests = [(path, 200, sha(b"manifest")), (path + "/git/" + sha(b"git"), 200, sha(b"git"))]
        with self.assertRaisesRegex(RuntimeError, "full batch"):
            check_delivery(env, pool, requests, sha(b"runtime"))
        requests.append((path + "/runtime/" + sha(b"runtime"), 200, sha(b"runtime")))
        check_delivery(env, pool, requests, sha(b"runtime"))
        for changes in ({"GRASP_RUNNER_POOL": "other"}, {"GRASP_RUNNER_SERVERS": "old"},
                        {"GRASP_RUNTIME_URL": "http://other" + path}):
            with self.assertRaisesRegex(RuntimeError, "test pool"):
                check_delivery(env | changes, pool, requests, sha(b"runtime"))
        with self.assertRaisesRegex(RuntimeError, "legacy"):
            check_delivery(env, pool, requests + [("/sandbox-inject/old", 200, "")], sha(b"runtime"))

    def test_readiness_before_authenticated_capabilities(self):
        env = {"SBGW_CONTROL_ADDR": "localhost:8090", "SBGW_API_KEYS": "fixture", "SBGW_DOCKER_IMAGE": "expected"}
        with patch.object(gateway_fixture, "urlopen") as fetch:
            response = fetch.return_value.__enter__.return_value
            response.status = 200
            response.read.return_value = b'{"version":2,"driver":"docker","defaultImage":"stale"}'
            with self.assertRaisesRegex(RuntimeError, "different image"):
                gateway_fixture.wait_gateway(env, Mock(poll=lambda: None), 5)
            ready, capabilities = fetch.call_args_list
            self.assertEqual(ready.args[0], "http://localhost:8090/readyz")
            self.assertEqual(capabilities.args[0].full_url, "http://localhost:8090/api/v1/capabilities")
            self.assertEqual(capabilities.args[0].get_header("Authorization"), "Bearer fixture")


if __name__ == "__main__":
    unittest.main()
