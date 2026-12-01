#!/usr/bin/env python3
"""Publish a pinned Grasp image as a Tencent Cloud AGS sandbox tool, then probe one guest.

Operator tooling for the gateway's `e2b.dialect: tencent-ags`. The image must
already be pushed to TCR/CCR from ags.Dockerfile. --dry-run validates inputs
without importing SDKs or contacting Tencent Cloud.
"""

from __future__ import annotations

import argparse
import importlib.metadata
import importlib.util
import json
import os
from pathlib import Path
import re
import shlex
import sys
import time
from typing import Any, Callable


_SPEC = importlib.util.spec_from_file_location("grasp_prepare_template", Path(__file__).resolve().parent / "prepare-template.py")
base = importlib.util.module_from_spec(_SPEC)
_SPEC.loader.exec_module(base)
PreparationError = base.PreparationError

AGS_SDK_PACKAGE = "tencentcloud-sdk-python-ags"
AGS_SDK_VERSION = "3.1.216"
DIALECT = "tencent-ags"
# Gateway bootstrap needs envd's explicit closed stdin (0.3.0+). AGS reports a
# fixed envdVersion, so the binary in the image is checked instead.
ENVD_MINIMUM = (0, 3, 0)
ENVD_PORT = 49983
RELAY_PORT = 8081
# AGS Resources.Storage tiers; larger disks need a Tencent Cloud ticket.
STORAGE_TIERS = (1, 5, 10, 20)
# Desktop workspace floor on AGS, below E2B's 30 GiB because of the 20Gi tier cap.
DESKTOP_MIN_WORKSPACE_GIB = 10
IMAGE_PATTERN = re.compile(
    r"(?P<repository>[a-z0-9][a-z0-9._/-]*):(?P<tag>[A-Za-z0-9_][A-Za-z0-9_.-]{0,127})@(?P<digest>sha256:[0-9a-f]{64})\Z")
TOOL_NAME_PATTERN = re.compile(r"[a-z][a-z0-9-]{0,49}\Z")
REGION_PATTERN = re.compile(r"[a-z]{2}-[a-z]+(?:-[a-z0-9]+)*\Z")
ROLE_PATTERN = re.compile(r"qcs::cam::uin/[0-9]+:roleName/[A-Za-z0-9_+=,.@-]{1,128}\Z")
TOOL_ID_PATTERN = re.compile(r"sdt-[a-z0-9]{1,64}\Z")
ERROR_CODE_PATTERN = re.compile(r"[A-Za-z][A-Za-z0-9.]{0,127}")
PRECACHE_PENDING = ("Pending", "Processing")


def parser() -> argparse.ArgumentParser:
    result = argparse.ArgumentParser(description=__doc__)
    result.add_argument("--image", required=True, help="Pushed AGS image as REPOSITORY:TAG@sha256:<digest printed by docker push>")
    result.add_argument("--registry-type", required=True, choices=("personal", "enterprise"), help="CCR personal or TCR enterprise")
    result.add_argument("--role-arn", required=True, help="CAM role (carrier: Agent Runtime) that can pull the image")
    result.add_argument("--region", default="ap-guangzhou")
    result.add_argument("--tool-name", required=True, help="New, versioned AGS sandbox tool name")
    result.add_argument("--name", required=True, help="Gateway template name, e.g. standard")
    result.add_argument("--cpu-count", required=True, type=int)
    result.add_argument("--memory-mb", required=True, type=int, help="Guest memory in MiB; a multiple of 1024")
    result.add_argument("--storage-gib", type=int, default=20, choices=STORAGE_TIERS, help="AGS disk tier")
    result.add_argument("--minimum-workspace-gib", type=int,
                        help="Required initially available workspace bytes / 2**30; below --storage-gib "
                             "(default: --storage-gib minus 1). --desktop needs 10 or more, so the 20 GiB tier")
    result.add_argument("--precache-timeout", type=int, default=7200, help="Seconds to wait for image precache")
    result.add_argument("--tool-timeout", type=int, default=900, help="Seconds to wait for the tool to become ACTIVE")
    result.add_argument("--repo-root", type=Path, default=Path(__file__).resolve().parents[3])
    result.add_argument("--request-timeout", type=int, default=240, help="SDK request timeout in seconds")
    result.add_argument("--output", type=Path, help="Optional credential-free result JSON, written with mode 0600")
    result.add_argument("--desktop", action="store_true", help="The image is the desktop variant")
    result.add_argument("--dry-run", action="store_true", help="Validate and print the plan without SDKs or cloud calls")
    return result


def validate(args: argparse.Namespace) -> dict[str, Any]:
    image = IMAGE_PATTERN.fullmatch(args.image)
    if not image or "//" in args.image:
        raise PreparationError("--image must be REPOSITORY:TAG@sha256:<64 lowercase hex>")
    if not TOOL_NAME_PATTERN.fullmatch(args.tool_name):
        raise PreparationError("--tool-name must be 1-50 lowercase letters, digits or hyphens and start with a letter")
    if not REGION_PATTERN.fullmatch(args.region):
        raise PreparationError("--region must be a Tencent Cloud region such as ap-guangzhou")
    if not ROLE_PATTERN.fullmatch(args.role_arn):
        raise PreparationError("--role-arn must be qcs::cam::uin/<uin>:roleName/<name>")
    if args.memory_mb <= 0 or args.memory_mb % 1024:
        raise PreparationError("--memory-mb must be a positive multiple of 1024")
    if min(args.precache_timeout, args.tool_timeout) <= 0:
        raise PreparationError("precache and tool timeouts must be positive")
    if args.minimum_workspace_gib is None:
        args.minimum_workspace_gib = args.storage_gib - 1
    if args.desktop and args.storage_gib <= DESKTOP_MIN_WORKSPACE_GIB:
        raise PreparationError("--desktop needs --storage-gib 20: its " + str(DESKTOP_MIN_WORKSPACE_GIB)
                               + " GiB minimum workspace must stay below the disk tier")
    if not 0 < args.minimum_workspace_gib < args.storage_gib:
        raise PreparationError("--minimum-workspace-gib must be positive and below --storage-gib (filesystem overhead)")
    plan = base.validate(argparse.Namespace(
        image=image["repository"] + "@" + image["digest"], alias=args.tool_name, name=args.name,
        cpu_count=args.cpu_count, memory_mb=args.memory_mb, minimum_workspace_gib=args.minimum_workspace_gib,
        min_free_disk_mb=None, desktop=args.desktop, repo_root=args.repo_root, request_timeout=args.request_timeout),
        desktop_min_workspace_gib=DESKTOP_MIN_WORKSPACE_GIB)
    plan.pop("alias")
    plan.update(
        provider=DIALECT, image=args.image,
        imageDigest=image["digest"], registryType=args.registry_type, region=args.region,
        apiURL="https://api." + args.region + ".tencentags.com", toolName=args.tool_name,
        storageGiB=args.storage_gib, envdMinimum=".".join(map(str, ENVD_MINIMUM)),
    )
    return plan


def tool_request(args: argparse.Namespace, plan: dict[str, Any]) -> dict[str, Any]:
    return {
        "ToolName": args.tool_name,
        "ToolType": "custom",
        "Description": "Grasp environment " + plan["imageDigest"][:19],
        "NetworkConfiguration": {"NetworkMode": "PUBLIC"},
        "RoleArn": args.role_arn,
        "CustomConfiguration": {
            # tag@digest: AGS rejects the tool if the tag no longer resolves to this digest.
            "Image": plan["image"],
            "ImageRegistryType": args.registry_type,
            # envd only: the gateway uploads and starts its relay and bootstrap.
            "Command": ["/usr/bin/envd"],
            "Args": [],
            "Ports": [{"Name": "envd", "Port": ENVD_PORT, "Protocol": "TCP"},
                      {"Name": "relay", "Port": RELAY_PORT, "Protocol": "TCP"}],
            "Resources": {"CPU": str(args.cpu_count), "Memory": str(args.memory_mb // 1024) + "Gi",
                          "Storage": str(args.storage_gib) + "Gi"},
            "Probe": {"HttpGet": {"Path": "/health", "Port": ENVD_PORT, "Scheme": "HTTP"},
                      "ReadyTimeoutMs": 30000, "ProbeTimeoutMs": 1000, "ProbePeriodMs": 1000,
                      "SuccessThreshold": 1, "FailureThreshold": 100},
        },
    }


def wait_until(check: Callable[[], bool], timeout: int, message: str, sleep: Callable[[float], None],
               clock: Callable[[], float], interval: float = 10) -> None:
    deadline = clock() + timeout
    while not check():
        if clock() >= deadline:
            raise PreparationError(message)
        sleep(interval)


def precache(ags: Any, args: argparse.Namespace, plan: dict[str, Any], report: dict[str, Any],
             sleep: Callable[[float], None], clock: Callable[[], float]) -> None:
    created = ags.call("CreatePreCacheImageTask", {"Image": plan["image"], "ImageRegistryType": args.registry_type})
    precache_id = created.get("PreCacheImageId")
    if not isinstance(precache_id, str) or not precache_id:
        raise PreparationError("AGS did not return a precache identifier")
    report["preCacheImageID"] = precache_id
    state: dict[str, Any] = {}

    def done() -> bool:
        state.update(ags.call("DescribePreCacheImageTask", {"PreCacheImageId": precache_id}))
        if state.get("Status") in PRECACHE_PENDING:
            return False
        if state.get("Status") != "Success":
            raise PreparationError("AGS image precache did not succeed")
        return True

    wait_until(done, args.precache_timeout, "AGS image precache timed out", sleep, clock)
    # The registry tag must still name the pinned digest the operator approved.
    if state.get("ImageDigest") != plan["imageDigest"]:
        raise PreparationError("the precached image digest differs from the pinned --image digest")
    report["cachedImageSizeBytes"] = state.get("CachedImageSizeBytes")


def create_tool(ags: Any, args: argparse.Namespace, plan: dict[str, Any], report: dict[str, Any],
                sleep: Callable[[float], None], clock: Callable[[], float]) -> str:
    tool_id = ags.call("CreateSandboxTool", tool_request(args, plan)).get("ToolId")
    if not isinstance(tool_id, str) or not TOOL_ID_PATTERN.fullmatch(tool_id):
        raise PreparationError("AGS returned an invalid sandbox tool identifier")
    report["toolID"] = tool_id
    state: dict[str, Any] = {}

    def active() -> bool:
        tools = ags.call("DescribeSandboxToolList", {"ToolIds": [tool_id]}).get("SandboxToolSet") or []
        if len(tools) != 1 or tools[0].get("ToolId") != tool_id:
            raise PreparationError("AGS sandbox tool lookup returned an unexpected result")
        state.update(tools[0])
        if state.get("Status") in ("CREATING", "UPDATING"):
            return False
        if state.get("Status") != "ACTIVE":
            code = ERROR_CODE_PATTERN.match(str(state.get("StatusReason") or ""))
            report["toolStatusReason"] = code.group(0) if code else ""
            raise PreparationError("AGS sandbox tool did not become ACTIVE")
        return True

    wait_until(active, args.tool_timeout, "AGS sandbox tool did not become ACTIVE in time", sleep, clock, interval=5)
    if (state.get("CustomConfiguration") or {}).get("ImageDigest") != plan["imageDigest"]:
        raise PreparationError("the AGS sandbox tool resolved a different image digest")
    return tool_id


def probe(sandbox_class: Any, args: argparse.Namespace, plan: dict[str, Any], tool_id: str,
          report: dict[str, Any], owned: dict[str, Any]) -> dict[str, Any]:
    guest = sandbox_class.create(
        tool_id, domain=args.region + ".tencentags.com", timeout=300, secure=True, allow_internet_access=False,
        lifecycle={"on_timeout": "kill", "auto_resume": False}, network={"allow_public_traffic": False},
        envs=base.BUILD_ENV, metadata={"grasp.template.prepare": args.tool_name}, request_timeout=args.request_timeout,
    )
    owned["guest"] = guest
    guest_id = getattr(guest, "sandbox_id", "")
    if isinstance(guest_id, str) and base.ID_PATTERN.fullmatch(guest_id):
        report["probeSandboxID"] = guest_id
    info = guest.get_info()
    if info.template_id != tool_id or info.cpu_count != args.cpu_count or info.memory_mb != args.memory_mb:
        raise PreparationError("the private guest tool, CPU or memory differs from the requested profile")
    command = "bash -lc " + shlex.quote(base.validation_command(plan, require_disk=True, envd_minimum=ENVD_MINIMUM))
    # AGS resets envd's default workdir to /workspace whenever envs are sent.
    result = guest.commands.run(command, user="root", cwd="/", timeout=120)
    if result.exit_code != 0:
        raise PreparationError("private dependency/capacity probe failed; inspect the owned tool privately")
    found = json.loads(result.stdout)
    if (found.get("status") != "passed" or found.get("imageLevel") != plan["imageLevel"]
            or found.get("bootstrapSHA256") != plan["bootstrapSHA256"]
            or found.get("nativeCLIs") != list(base.NATIVE_CLIS)
            or found.get("desktop") is not plan["desktop"]
            or not isinstance(found.get("envdVersion"), str)
            or type(found.get("workspaceAvailableBytes")) is not int
            or found["workspaceAvailableBytes"] < args.minimum_workspace_gib * (1 << 30)):
        raise PreparationError("the private guest did not confirm required environment, envd and initial disk capacity")
    return found


def prepare(args: argparse.Namespace, ags: Any, sandbox_class: Any,
            sleep: Callable[[float], None] = time.sleep, clock: Callable[[], float] = time.monotonic) -> dict[str, Any]:
    plan = validate(args)
    report: dict[str, Any] = {"status": "failed", "stage": "precache", **plan}
    owned: dict[str, Any] = {}
    try:
        precache(ags, args, plan, report, sleep, clock)
        report["stage"] = "tool"
        tool_id = create_tool(ags, args, plan, report, sleep, clock)
        report["stage"] = "probe"
        found = probe(sandbox_class, args, plan, tool_id, report, owned)
        report.update(status="passed", stage="complete", workspaceAvailableBytes=found["workspaceAvailableBytes"],
                      envdVersion=found["envdVersion"],
                      gatewayE2B={"dialect": DIALECT, "apiURL": plan["apiURL"]},
                      gatewayTemplates={args.name: {"templateID": tool_id, "cpuCores": args.cpu_count,
                                                    "memoryMB": args.memory_mb, "diskGi": args.minimum_workspace_gib}})
    except Exception as exc:
        report["errorClass"] = type(exc).__name__
        if isinstance(exc, PreparationError):
            report["message"] = str(exc)
    finally:
        guest = owned.get("guest")
        if guest is not None:
            try:
                guest.kill()
                report["probeCleanup"] = "deleted"
            except Exception as exc:
                report.update(status="failed", stage="cleanup", cleanupErrorClass=type(exc).__name__)
                report.pop("gatewayTemplates", None)
                report.pop("gatewayE2B", None)
    return report


def cloud_credential(credential: Any, environ: Any) -> Any:
    """Long-term keys, or temporary STS credentials when TENCENTCLOUD_SESSION_TOKEN is set."""
    token = environ.get("TENCENTCLOUD_SESSION_TOKEN", "").strip() or None
    return credential.Credential(environ["TENCENTCLOUD_SECRET_ID"].strip(), environ["TENCENTCLOUD_SECRET_KEY"].strip(), token)


class AGSClient:
    """Tencent Cloud API calls with operator-safe errors (codes only, never bodies)."""

    def __init__(self, region: str, request_timeout: int):
        from tencentcloud.ags.v20250920 import ags_client, models  # Lazy: dry runs and tests need no SDK.
        from tencentcloud.common import credential
        from tencentcloud.common.exception.tencent_cloud_sdk_exception import TencentCloudSDKException
        from tencentcloud.common.profile.client_profile import ClientProfile
        from tencentcloud.common.profile.http_profile import HttpProfile

        self._models, self._error = models, TencentCloudSDKException
        profile = ClientProfile(httpProfile=HttpProfile(reqTimeout=request_timeout))
        self._client = ags_client.AgsClient(cloud_credential(credential, os.environ), region, profile)

    def call(self, action: str, params: dict[str, Any]) -> dict[str, Any]:
        request = getattr(self._models, action + "Request")()
        request.from_json_string(json.dumps(params))
        try:
            return json.loads(getattr(self._client, action)(request).to_json_string())
        except self._error as exc:
            code = ERROR_CODE_PATTERN.match(str(exc.get_code() or ""))
            raise PreparationError(action + " was rejected by AGS: " + (code.group(0) if code else "unknown")) from None


def load_sdks(args: argparse.Namespace) -> tuple[Any, Any]:
    _, sandbox_class = base.load_sdk()
    try:
        installed = importlib.metadata.version(AGS_SDK_PACKAGE)
    except importlib.metadata.PackageNotFoundError:
        raise PreparationError("install requirements-ags.txt in a Python virtual environment") from None
    if installed != AGS_SDK_VERSION:
        raise PreparationError("the builder requires the exact " + AGS_SDK_PACKAGE + " version in requirements-ags.txt")
    return AGSClient(args.region, args.request_timeout), sandbox_class


def main(argv: list[str] | None = None) -> int:
    args = parser().parse_args(argv)
    try:
        plan = validate(args)
        if args.dry_run:
            report = {"status": "validated", "providerContacted": False, **plan}
        else:
            for name in ("TENCENTCLOUD_SECRET_ID", "TENCENTCLOUD_SECRET_KEY", "E2B_API_KEY"):
                if not os.environ.get(name, "").strip():
                    raise PreparationError("set " + name + " in the operator environment")
            ags, sandbox_class = load_sdks(args)
            report = prepare(args, ags, sandbox_class)
    except Exception as exc:
        report = {"status": "failed", "stage": "validation", "errorClass": type(exc).__name__}
        if isinstance(exc, PreparationError):
            report["message"] = str(exc)
    encoded = json.dumps(report, indent=2) + "\n"
    if args.output:
        fd = os.open(args.output, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
        with os.fdopen(fd, "w", encoding="utf-8") as handle:
            os.fchmod(handle.fileno(), 0o600)
            handle.write(encoded)
    print(encoded, end="")
    return 0 if report["status"] in ("passed", "validated") else 1


if __name__ == "__main__":
    sys.exit(main())
