"""Offline AGS template-preparation tests. No Tencent Cloud or E2B SDK is required."""

import contextlib
import importlib.util
import io
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile
from types import SimpleNamespace
import unittest
from unittest.mock import patch


HERE = Path(__file__).resolve().parent
SPEC = importlib.util.spec_from_file_location("grasp_prepare_ags_template", HERE / "prepare-ags-template.py")
tool = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(tool)
DIGEST = "sha256:" + "b" * 64
IMAGE = "ccr.ccs.tencentyun.com/team/grasp-ags:4.0.4-v1@" + DIGEST
ROLE = "qcs::cam::uin/100000001:roleName/grasp-ags-pull"


class FakeAGS:
    def __init__(self):
        self.calls = []
        self.precache = [{"Status": "Processing"}, {"Status": "Success", "ImageDigest": DIGEST, "CachedImageSizeBytes": 8}]
        self.tools = [{"Status": "CREATING"}, {"Status": "ACTIVE", "CustomConfiguration": {"ImageDigest": DIGEST}}]
        self.tool_id = "sdt-abc123"

    def call(self, action, params):
        self.calls.append((action, json.loads(json.dumps(params))))
        if action == "CreatePreCacheImageTask":
            return {"PreCacheImageId": "pcimg-1"}
        if action == "DescribePreCacheImageTask":
            return self.precache.pop(0) if len(self.precache) > 1 else self.precache[0]
        if action == "CreateSandboxTool":
            return {"ToolId": self.tool_id}
        if action == "DescribeSandboxToolList":
            state = self.tools.pop(0) if len(self.tools) > 1 else self.tools[0]
            return {"SandboxToolSet": [{"ToolId": self.tool_id, **state}]}
        raise AssertionError(action)

    def request(self, action):
        return next(params for name, params in self.calls if name == action)


class FakeSandbox:
    def __init__(self, probe, cpu=4, memory=8192, failure=None, cleanup_failure=None):
        self.probe, self.cpu, self.memory = probe, cpu, memory
        self.failure, self.cleanup_failure = failure, cleanup_failure
        self.sandbox_id = "probe-guest-1"
        self.commands = self
        self.deleted = False
        self.kwargs = self.run_kwargs = None

    def create(self, template, **kwargs):
        self.kwargs = {"template": template, **kwargs}
        return self

    def get_info(self):
        return SimpleNamespace(template_id=self.kwargs["template"], cpu_count=self.cpu, memory_mb=self.memory)

    def run(self, command, **kwargs):
        self.command, self.run_kwargs = command, kwargs
        if self.failure:
            raise self.failure
        return SimpleNamespace(exit_code=0, stdout=json.dumps(self.probe))

    def kill(self):
        self.deleted = True
        if self.cleanup_failure:
            raise self.cleanup_failure


class Clock:
    def __init__(self):
        self.now = 0.0

    def __call__(self):
        return self.now

    def sleep(self, seconds):
        self.now += seconds


class PrepareAGSTemplateTest(unittest.TestCase):
    def args(self, **changes):
        result = tool.parser().parse_args([
            "--image", IMAGE, "--registry-type", "personal", "--role-arn", ROLE,
            "--tool-name", "grasp-std-v1", "--name", "standard", "--cpu-count", "4", "--memory-mb", "8192",
        ])
        for name, value in changes.items():
            setattr(result, name, value)
        return result

    def setUp(self):
        plan = tool.validate(self.args())
        self.probe = {"status": "passed", "imageLevel": plan["imageLevel"], "bootstrapSHA256": plan["bootstrapSHA256"],
                      "nativeCLIs": list(tool.base.NATIVE_CLIS), "workspaceAvailableBytes": 21052456960,
                      "desktop": False, "envdVersion": "0.5.14"}
        self.ags, self.clock = FakeAGS(), Clock()

    def prepare(self, sandbox=None, args=None):
        self.sandbox = sandbox or FakeSandbox(self.probe)
        return tool.prepare(args or self.args(), self.ags, self.sandbox, sleep=self.clock.sleep, clock=self.clock)

    def test_validate_requires_pinned_tagged_image_and_ags_profile(self):
        plan = tool.validate(self.args())
        self.assertEqual(plan["image"], IMAGE)
        self.assertEqual(plan["minimumInitialWorkspaceGiB"], 19)
        self.assertEqual(plan["imageDigest"], DIGEST)
        self.assertEqual(plan["apiURL"], "https://api.ap-guangzhou.tencentags.com")
        self.assertNotIn("alias", plan)
        for changes in ({"image": IMAGE.split("@")[0]}, {"image": "ccr.ccs.tencentyun.com/team/grasp-ags@" + DIGEST},
                        {"image": IMAGE[:-1]}, {"image": "https://" + IMAGE}, {"tool_name": "1bad"},
                        {"tool_name": "Bad_Name"}, {"region": "guangzhou"}, {"role_arn": "ags-ccr-full"},
                        {"memory_mb": 3000}, {"memory_mb": 0}, {"precache_timeout": 0}, {"tool_timeout": -1},
                        {"minimum_workspace_gib": 20}, {"minimum_workspace_gib": 0}, {"cpu_count": 0}, {"name": "bad name"}):
            with self.subTest(changes=changes), self.assertRaises(tool.PreparationError):
                tool.validate(self.args(**changes))
        with self.assertRaises(SystemExit), contextlib.redirect_stderr(io.StringIO()):
            tool.parser().parse_args(["--image", IMAGE, "--registry-type", "personal", "--role-arn", ROLE, "--tool-name", "x",
                                      "--name", "s", "--cpu-count", "4", "--memory-mb", "8192", "--storage-gib", "30"])

    def test_workspace_default_follows_storage_tier(self):
        for storage, expected in ((20, 19), (10, 9), (5, 4)):
            with self.subTest(storage=storage):
                self.assertEqual(tool.validate(self.args(storage_gib=storage))["minimumInitialWorkspaceGiB"], expected)
        with self.assertRaises(tool.PreparationError):
            tool.validate(self.args(storage_gib=1))
        with self.assertRaises(tool.PreparationError) as caught:
            tool.validate(self.args(desktop=True, storage_gib=10))
        self.assertIn("--storage-gib 20", str(caught.exception))
        self.assertEqual(tool.validate(self.args(desktop=True))["minimumInitialWorkspaceGiB"], 19)
        args = self.args()
        tool.validate(args)
        self.assertIsNone(args.minimum_workspace_gib)
        report = self.prepare(args=self.args(storage_gib=10))
        self.assertEqual(report["status"], "passed", report)
        self.assertEqual(report["gatewayTemplates"]["standard"]["diskGi"], 9)
        self.assertEqual(self.ags.request("CreateSandboxTool")["CustomConfiguration"]["Resources"]["Storage"], "10Gi")

    def test_cloud_credential_supports_temporary_tokens(self):
        made = []
        fake = SimpleNamespace(Credential=lambda *parts: made.append(parts) or parts)
        tool.cloud_credential(fake, {"TENCENTCLOUD_SECRET_ID": " id ", "TENCENTCLOUD_SECRET_KEY": "key"})
        tool.cloud_credential(fake, {"TENCENTCLOUD_SECRET_ID": "id", "TENCENTCLOUD_SECRET_KEY": "key", "TENCENTCLOUD_SESSION_TOKEN": "sts"})
        tool.cloud_credential(fake, {"TENCENTCLOUD_SECRET_ID": "id", "TENCENTCLOUD_SECRET_KEY": "key", "TENCENTCLOUD_SESSION_TOKEN": " "})
        self.assertEqual(made, [("id", "key", None), ("id", "key", "sts"), ("id", "key", None)])

    def test_desktop_uses_ags_workspace_floor(self):
        for gib in (10, 19):
            with self.subTest(gib=gib):
                self.assertTrue(tool.validate(self.args(desktop=True, minimum_workspace_gib=gib))["desktop"])
        for changes in ({"minimum_workspace_gib": 9}, {"minimum_workspace_gib": 30}, {"cpu_count": 2}, {"memory_mb": 4096}):
            with self.subTest(changes=changes), self.assertRaises(tool.PreparationError):
                tool.validate(self.args(desktop=True, **{"minimum_workspace_gib": 10, **changes}))
        with self.assertRaises(tool.PreparationError):
            tool.base.validate(SimpleNamespace(**{**vars(self.args()), "image": "ghcr.io/x/grasp@" + DIGEST, "alias": "a",
                                                  "min_free_disk_mb": None, "desktop": True, "minimum_workspace_gib": 10}))

    def test_desktop_publish_probes_desktop_and_reports_ags_floor(self):
        args = self.args(desktop=True, name="desktop", minimum_workspace_gib=10)
        report = self.prepare(FakeSandbox({**self.probe, "desktop": True, "workspaceAvailableBytes": 11 * (1 << 30)}), args)
        self.assertEqual(report["status"], "passed", report)
        self.assertEqual(report["gatewayTemplates"]["desktop"], {"templateID": "sdt-abc123", "cpuCores": 4, "memoryMB": 8192, "diskGi": 10})
        self.assertIn("openbox", self.sandbox.command)
        self.assertIn("blender-mcp", self.sandbox.command)
        self.ags = FakeAGS()
        report = self.prepare(FakeSandbox({**self.probe, "desktop": True, "workspaceAvailableBytes": 9 * (1 << 30)}), args)
        self.assertEqual((report["status"], report["stage"]), ("failed", "probe"))

    def test_publish_probe_and_report_gateway_profile(self):
        report = self.prepare()
        self.assertEqual(report["status"], "passed", report)
        self.assertEqual([name for name, _ in self.ags.calls], [
            "CreatePreCacheImageTask", "DescribePreCacheImageTask", "DescribePreCacheImageTask",
            "CreateSandboxTool", "DescribeSandboxToolList", "DescribeSandboxToolList"])
        self.assertEqual(self.ags.request("CreatePreCacheImageTask"), {"Image": IMAGE, "ImageRegistryType": "personal"})
        request = self.ags.request("CreateSandboxTool")
        custom = request["CustomConfiguration"]
        self.assertEqual((request["ToolName"], request["ToolType"], request["RoleArn"]), ("grasp-std-v1", "custom", ROLE))
        self.assertEqual(request["NetworkConfiguration"], {"NetworkMode": "PUBLIC"})
        self.assertEqual(custom["Image"], IMAGE)
        self.assertEqual(custom["Command"], ["/usr/bin/envd"])
        self.assertEqual(custom["Ports"], [{"Name": "envd", "Port": 49983, "Protocol": "TCP"}])
        self.assertEqual(custom["Resources"], {"CPU": "4", "Memory": "8Gi", "Storage": "20Gi"})
        self.assertEqual(custom["Probe"]["HttpGet"], {"Path": "/health", "Port": 49983, "Scheme": "HTTP"})
        self.assertEqual(self.sandbox.kwargs["template"], "sdt-abc123")
        self.assertEqual(self.sandbox.kwargs["domain"], "ap-guangzhou.tencentags.com")
        self.assertTrue(self.sandbox.kwargs["secure"])
        self.assertFalse(self.sandbox.kwargs["allow_internet_access"])
        self.assertEqual(self.sandbox.run_kwargs, {"user": "root", "cwd": "/", "timeout": 120})
        self.assertIn("/usr/bin/envd", self.sandbox.command)
        self.assertTrue(self.sandbox.deleted)
        self.assertEqual(report["probeCleanup"], "deleted")
        self.assertEqual(report["envdVersion"], "0.5.14")
        self.assertEqual(report["gatewayE2B"], {"dialect": "tencent-ags", "apiURL": "https://api.ap-guangzhou.tencentags.com"})
        self.assertEqual(report["gatewayTemplates"], {"standard": {"templateID": "sdt-abc123", "cpuCores": 4, "memoryMB": 8192, "diskGi": 19}})

    def test_precache_failures_stop_before_tool_creation(self):
        cases = (
            ([{"Status": "Failed"}], "AGS image precache did not succeed"),
            ([{"Status": "Success", "ImageDigest": "sha256:" + "c" * 64}], "the precached image digest differs from the pinned --image digest"),
            ([{"Status": "Pending"}], "AGS image precache timed out"),
        )
        for states, message in cases:
            with self.subTest(message=message):
                self.ags = FakeAGS()
                self.ags.precache = states
                report = self.prepare()
                self.assertEqual((report["status"], report["stage"], report["message"]), ("failed", "precache", message))
                self.assertNotIn("CreateSandboxTool", [name for name, _ in self.ags.calls])
                self.assertNotIn("gatewayTemplates", report)

    def test_precache_without_identifier_fails(self):
        self.ags.call = lambda action, params: {}
        report = self.prepare()
        self.assertEqual(report["message"], "AGS did not return a precache identifier")

    def test_tool_failures_report_only_error_codes(self):
        cases = (
            ({"Status": "FAILED", "StatusReason": "AuthFailure.Registry: DO_NOT_PRINT body"}, "AGS sandbox tool did not become ACTIVE"),
            ({"Status": "ACTIVE", "CustomConfiguration": {"ImageDigest": "sha256:" + "c" * 64}}, "the AGS sandbox tool resolved a different image digest"),
            ({"Status": "CREATING"}, "AGS sandbox tool did not become ACTIVE in time"),
        )
        for state, message in cases:
            with self.subTest(message=message):
                self.ags = FakeAGS()
                self.ags.tools = [state]
                report = self.prepare()
                self.assertEqual((report["status"], report["stage"], report["message"]), ("failed", "tool", message))
                self.assertEqual(report["toolID"], "sdt-abc123")
                self.assertNotIn("DO_NOT_PRINT", json.dumps(report))
        self.assertEqual(self.prepare_failed_tool_reason(), "AuthFailure.Registry")

    def prepare_failed_tool_reason(self):
        self.ags = FakeAGS()
        self.ags.tools = [{"Status": "FAILED", "StatusReason": "AuthFailure.Registry: DO_NOT_PRINT"}]
        return self.prepare()["toolStatusReason"]

    def test_tool_identity_is_checked(self):
        for tool_id in ("", "../x", "sdt-UPPER"):
            with self.subTest(tool_id=tool_id):
                self.ags = FakeAGS()
                self.ags.tool_id = tool_id
                self.assertEqual(self.prepare()["message"], "AGS returned an invalid sandbox tool identifier")
        self.ags = FakeAGS()
        original = self.ags.call
        self.ags.call = lambda action, params: {"SandboxToolSet": []} if action == "DescribeSandboxToolList" else original(action, params)
        self.assertEqual(self.prepare()["message"], "AGS sandbox tool lookup returned an unexpected result")

    def test_probe_rejections_clean_up_and_withhold_profile(self):
        changes = ({"envdVersion": None}, {"workspaceAvailableBytes": 18 * (1 << 30)}, {"desktop": True},
                   {"imageLevel": -1}, {"status": "failed"})
        for change in changes:
            with self.subTest(change=change):
                self.ags = FakeAGS()
                report = self.prepare(FakeSandbox({**self.probe, **change}))
                self.assertEqual((report["status"], report["stage"]), ("failed", "probe"))
                self.assertNotIn("gatewayTemplates", report)
                self.assertNotIn("gatewayE2B", report)
                self.assertTrue(self.sandbox.deleted)
        self.ags = FakeAGS()
        report = self.prepare(FakeSandbox(self.probe, memory=4096))
        self.assertEqual(report["message"], "the private guest tool, CPU or memory differs from the requested profile")
        self.assertEqual(report["probeSandboxID"], "probe-guest-1")

    def test_probe_nonzero_exit_and_provider_errors_are_private(self):
        sandbox = FakeSandbox(self.probe)
        sandbox.run = lambda command, **kwargs: SimpleNamespace(exit_code=1, stdout="E2B_API_KEY=DO_NOT_PRINT")
        report = self.prepare(sandbox)
        self.assertEqual(report["message"], "private dependency/capacity probe failed; inspect the owned tool privately")
        self.ags = FakeAGS()
        report = self.prepare(FakeSandbox(self.probe, failure=RuntimeError("DO_NOT_PRINT provider body")))
        self.assertEqual(report["errorClass"], "RuntimeError")
        self.assertNotIn("DO_NOT_PRINT", json.dumps(report))

    def test_cleanup_failure_reports_owned_guest(self):
        report = self.prepare(FakeSandbox(self.probe, cleanup_failure=RuntimeError("DO_NOT_PRINT")))
        self.assertEqual((report["status"], report["stage"]), ("failed", "cleanup"))
        self.assertEqual(report["probeSandboxID"], "probe-guest-1")
        self.assertNotIn("gatewayTemplates", report)
        self.assertNotIn("gatewayE2B", report)
        self.assertNotIn("DO_NOT_PRINT", json.dumps(report))

    def test_dry_run_needs_no_sdk_and_writes_private_json(self):
        with tempfile.TemporaryDirectory() as tmp:
            output = Path(tmp) / "result.json"
            argv = ["--image", IMAGE, "--registry-type", "enterprise", "--role-arn", ROLE, "--tool-name", "grasp-std-v1",
                    "--name", "standard", "--cpu-count", "4", "--memory-mb", "8192", "--dry-run", "--output", str(output)]
            stdout = io.StringIO()
            with patch.object(tool, "load_sdks", side_effect=AssertionError("SDK must not load")), \
                    patch.dict(os.environ, {"TENCENTCLOUD_SECRET_KEY": "DO_NOT_PRINT"}), contextlib.redirect_stdout(stdout):
                self.assertEqual(tool.main(argv), 0)
            result = json.loads(stdout.getvalue())
            self.assertEqual((result["status"], result["providerContacted"], result["registryType"]), ("validated", False, "enterprise"))
            self.assertNotIn("DO_NOT_PRINT", output.read_text())
            self.assertEqual(output.stat().st_mode & 0o777, 0o600)

    def test_main_requires_operator_credentials(self):
        argv = ["--image", IMAGE, "--registry-type", "personal", "--role-arn", ROLE, "--tool-name", "grasp-std-v1",
                "--name", "standard", "--cpu-count", "4", "--memory-mb", "8192"]
        stdout = io.StringIO()
        with patch.object(tool, "load_sdks", side_effect=AssertionError("SDK must not load")), \
                patch.dict(os.environ, {"TENCENTCLOUD_SECRET_ID": "", "TENCENTCLOUD_SECRET_KEY": "", "E2B_API_KEY": ""}), \
                contextlib.redirect_stdout(stdout):
            self.assertEqual(tool.main(argv), 1)
        self.assertEqual(json.loads(stdout.getvalue())["message"], "set TENCENTCLOUD_SECRET_ID in the operator environment")
        stdout = io.StringIO()
        env = {"TENCENTCLOUD_SECRET_ID": "id", "TENCENTCLOUD_SECRET_KEY": "key", "E2B_API_KEY": "key"}
        with patch.object(tool, "load_sdks", return_value=(self.ags, FakeSandbox(self.probe))), \
                patch.object(tool, "prepare", return_value={"status": "passed"}) as prepare, \
                patch.dict(os.environ, env), contextlib.redirect_stdout(stdout):
            self.assertEqual(tool.main(argv), 0)
        prepare.assert_called_once()

    def test_sdk_versions_must_match_pins(self):
        with patch.object(tool.base, "load_sdk", return_value=(None, FakeSandbox)), \
                patch.object(tool.importlib.metadata, "version", return_value="0.0.0"), \
                self.assertRaises(tool.PreparationError):
            tool.load_sdks(self.args())
        missing = tool.importlib.metadata.PackageNotFoundError
        with patch.object(tool.base, "load_sdk", return_value=(None, FakeSandbox)), \
                patch.object(tool.importlib.metadata, "version", side_effect=missing), \
                self.assertRaises(tool.PreparationError):
            tool.load_sdks(self.args())
        pins = (HERE / "requirements-ags.txt").read_text()
        self.assertIn(tool.AGS_SDK_PACKAGE + "==" + tool.AGS_SDK_VERSION, pins)

    def test_dockerfile_profile_matches_e2b_template_defaults(self):
        dockerfile = (HERE / "ags.Dockerfile").read_text()
        block = re.search(r"<<'GRASP_PROFILE' /etc/profile.d/grasp-e2b-env.sh\n(.*?)GRASP_PROFILE\n", dockerfile, re.S)
        expected = "".join(tool.base.profile_line(name, value) for name, value in tool.base.BUILD_ENV.items())
        self.assertIsNotNone(block)
        self.assertEqual(block.group(1), expected)
        self.assertRegex(dockerfile, r"ENVD_IMAGE=ccr\.ccs\.tencentyun\.com/ags-image/envd:v0\.5\.14@sha256:[0-9a-f]{64}\n")
        self.assertIn("/usr/bin/envd", dockerfile)


class EnvdProbeTest(unittest.TestCase):
    """Executes the in-guest validation script's envd section against a fake root."""

    def run_probe(self, version, present=("/bin/sh", "/bin/bash", "/usr/bin/nice")):
        args = PrepareAGSTemplateTest.args(PrepareAGSTemplateTest())
        plan = tool.validate(args)
        script = tool.base.validation_command(plan, require_disk=False, envd_minimum=tool.ENVD_MINIMUM)
        code = script.split("\n", 1)[1].rsplit("GRASP_TEMPLATE_VALIDATE", 1)[0]
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / "grasp-bootstrap.sh").write_bytes((args.repo_root / tool.base.BOOTSTRAP).read_bytes())
            (root / "grasp-bootstrap.sh").chmod(0o755)
            (root / "etc").mkdir()
            (root / "etc/grasp-image-level").write_text(str(plan["imageLevel"]) + "\n")
            for sdk in tool.base.AGENT_SDKS:
                (root / sdk.lstrip("/")).parent.mkdir(parents=True)
                (root / sdk.lstrip("/")).write_text("{}")
            native = root / "native"
            native.write_text("#!/bin/sh\n")
            real_access = os.access

            def access(path, mode):
                return path in present if str(path).startswith(("/bin/", "/usr/bin/")) else real_access(path, mode)

            def run(argv, **kwargs):
                if isinstance(version, Exception):
                    raise version
                return SimpleNamespace(stdout=version + "\n")

            stdout = io.StringIO()
            with patch("pathlib.Path", side_effect=lambda path: root / str(path).lstrip("/")), \
                    patch("shutil.which", side_effect=lambda name: "/native" if name in tool.base.NATIVE_CLIS else "/usr/bin/" + name), \
                    patch("glob.glob", return_value=[str(native)]), patch("os.access", side_effect=access), \
                    patch("subprocess.run", side_effect=run), contextlib.redirect_stdout(stdout):
                exec(compile(code, "<template-validation>", "exec"), {})
            return json.loads(stdout.getvalue())

    def test_envd_version_and_dependencies(self):
        for version in ("0.5.14", "v0.3.0", "0.3.1-rc.1", "1.0.0+build.2"):
            with self.subTest(version=version):
                self.assertEqual(self.run_probe(version)["envdVersion"], version)
        message = "envd in the image is missing or older than gateway bootstrap requires"
        for version in ("0.2.11", "0.3.0-rc.1", "", "envd 0.5.14", subprocess.TimeoutExpired("envd", 10), OSError("missing")):
            with self.subTest(version=version), self.assertRaises(SystemExit) as caught:
                self.run_probe(version)
            self.assertEqual(str(caught.exception), message)
        with self.assertRaises(SystemExit) as caught:
            self.run_probe("0.5.14", present=("/bin/sh", "/bin/bash"))
        self.assertEqual(str(caught.exception), "envd runtime dependencies are missing: /usr/bin/nice")

    def test_standard_e2b_probe_skips_envd(self):
        plan = tool.base.validate(SimpleNamespace(**{**vars(PrepareAGSTemplateTest.args(PrepareAGSTemplateTest())),
                                                      "image": "ghcr.io/x/grasp@" + DIGEST, "alias": "a", "min_free_disk_mb": None,
                                                      "minimum_workspace_gib": 19}))
        self.assertIn('"envdMinimum": null', tool.base.validation_command(plan, require_disk=False))


if __name__ == "__main__":
    unittest.main()
