#!/usr/bin/env python3
"""Build a selected product in a private working tree. Only tracked sources are copied."""

import argparse
import hashlib
import json
import os
from pathlib import Path
import secrets
import shutil
import subprocess
import tempfile


ROOT = Path(__file__).resolve().parent.parent
PROFILES = {p.stem: str(p.relative_to(ROOT)) for p in (ROOT / "profiles").glob("*.yaml")}
FIXTURES = {
    "core-only": "cmd/gen-plugins/testdata/core-only.yaml",
    "github-only-reference": "cmd/gen-plugins/testdata/github-only-reference.yaml",
    "web-without-artifact": "cmd/gen-plugins/testdata/web-without-artifact.yaml",
    "web-without-artifact-with-reference": "cmd/gen-plugins/testdata/web-without-artifact-with-reference.yaml",
    "web-without-extensions": "internal/buildmanifest/testdata/web-without-extensions.yaml",
    "without-desktop-browser": "cmd/gen-plugins/testdata/without-desktop-browser.yaml",
    "without-ssh-gateway": "cmd/gen-plugins/testdata/without-ssh-gateway.yaml",
    "without-page-harness": "cmd/gen-plugins/testdata/without-page-harness.yaml",
}


def run(directory, *args, capture=False):
    env = {key: value for key, value in os.environ.items()
           if not key.startswith(("GRASP_", "SBGW_", "SANDBOX_"))}
    if args[0] == "docker":
        env = {key: env[key] for key in ("PATH", "LANG") if key in env}
        env["HOME"] = str(directory.parent)
    result = subprocess.run(
        args, cwd=directory, text=True, stdout=subprocess.PIPE if capture else None,
        check=True, env={**env, "GRASP_PLUGINS": "", "GOWORK": "off"},
    )
    return result.stdout


def copy_project(target):
    for name in run(ROOT, "git", "ls-files", "-z", capture=True).split("\0"):
        if not name or not (ROOT / name).is_file():
            continue
        destination = target / name
        destination.parent.mkdir(parents=True, exist_ok=True)
        shutil.copy2(ROOT / name, destination, follow_symlinks=False)


def select_sources(root, product):
    for directory in (root / "plugins").iterdir():
        if not directory.is_dir():
            continue
        if directory.name not in product["Plugins"]:
            shutil.rmtree(directory)
            continue
        selected = product["Parts"].get(directory.name, [])
        for folder in (directory / "parts", directory / "web/parts"):
            if not folder.exists():
                continue
            for part in folder.iterdir():
                if part.stem not in selected:
                    if part.is_dir():
                        shutil.rmtree(part)
                    else:
                        part.unlink()


def verify_packages(product, deps):
    prefix = "github.com/cocofhu/grasp/"
    selected = set(product["Plugins"])
    drawer = {"web", "page-harness"} <= selected
    if ("embed" in product["Parts"].get("page-harness", [])) != drawer:
        raise ValueError("drawer dependency disagrees with the Web and Page Harness selection")
    linked = set()
    for line in deps.splitlines():
        if line.startswith("github.com/go-rod/rod") and "desktop-browser" not in selected:
            raise ValueError(f"desktop automation linked without desktop-browser: {line}")
        if not line.startswith(prefix):
            continue
        path = line[len(prefix):].split("/")
        if path[0] == "internal":
            raise ValueError(f"build or test package linked by product: {line}")
        if path[0] != "plugins" or len(path) < 2:
            continue
        owner = path[1]
        if not drawer and path[1:3] == ["page-harness", "embed"]:
            raise ValueError(f"drawer service linked without the drawer: {line}")
        if owner not in selected:
            raise ValueError(f"unselected plugin linked by product: {line}")
        if len(path) > 3 and path[2] == "parts":
            if path[3] not in product["Parts"].get(owner, ()):
                raise ValueError(f"unselected source linked by product: {line}")
            linked.add((owner, path[3]))
    missing = {(owner, part) for owner, parts in product["Parts"].items() for part in parts} - linked
    if missing:
        raise ValueError(f"selected sources missing from product: {sorted(missing)}")


def verify_binary(binary, product):
    """Check implementations and resources that package-level checks cannot see."""
    symbols = run(binary.parent, "go", "tool", "nm", str(binary), capture=True)
    data = binary.read_bytes()
    if "ssh-gateway" not in product["Plugins"] and (
            b"SSH-2.0-GraspGateway" in data or b"GRASP_SSH_GATEWAY_ENABLED" in data or b"/ssh-gateway" in data):
        raise ValueError("SSH listener, route or settings linked without ssh-gateway")
    if "reference" not in product["Plugins"] and ".SearchLaunchReferences" in symbols:
        raise ValueError("launch reference search linked without reference")
    if "conversation" not in product["Parts"].get("reference", []):
        for method in ("ReferenceCandidates", "PinnedReferenceAnchor", "ReadReferenceCandidatePage", "ReadPinnedReferenceAnchor"):
            if "." + method + "\n" in symbols:
                raise ValueError(f"conversation index linked without reference/conversation: {method}")
    if "github" not in product["Parts"].get("reference", []):
        for method in ("githubRefClient", "PickGitHubToken", "GitHubReferenceToken"):
            if method in symbols:
                raise ValueError(f"GitHub reference code linked without reference/github: {method}")
    if "artifact" not in product["Plugins"]:
        if "plugins/artifact/internal/delivery.Commit" in symbols:
            raise ValueError("file delivery transaction linked without artifact")
        if b'table "artifact_versions"\n' in data:
            raise ValueError("unselected artifact schema embedded")
        if b'"pin_artifact_revision":' in data:
            raise ValueError("artifact tool messages embedded without artifact")
        for method in (
            "RunFileTool", "WriteArtifact", "UploadImageArtifact", "DoctorArtifactSession",
            "BindWorkspace", "PinArtifact", "ConversationEmbedArtifacts",
            "EmbeddedArtifacts", "serveArtifactVersion", "CommitDelivery", "ArtifactDelivered",
        ):
            if "." + method in symbols:
                raise ValueError(f"artifact implementation linked without artifact: {method}")
    if "reference" not in product["Plugins"]:
        for method in (
            "MCPReferenceArtifact", "ResolveArtifactReference", "ReadReference", "readReference",
            "LaunchReferenceScope", "ConversationReferenceSummary",
        ):
            if "." + method + "\n" in symbols:
                raise ValueError(f"reference handler linked without reference: {method}")
    if "workspace-changes" not in product["Plugins"]:
        for method in (
            "CaptureWorkspaceTrees", "CompareWorkspaceTrees", "ExportWorkspaceTree", "RestoreWorkspaceTree",
            "RefreshWorkspaceChanges", "WorkspaceChanges).Archive", "WorkspaceChanges).Refresh",
            "WorkspaceChanges.Archive", "WorkspaceChanges.Refresh",
        ):
            if "." + method in symbols:
                raise ValueError(f"workspace change method linked without workspace-changes: {method}")
    for name in ("embed_sessions", "embed_tickets"):
        present = f'table "{name}"\n'.encode() in data
        if present != ("embed" in product["Parts"].get("page-harness", [])):
            raise ValueError(f"{name} schema disagrees with the drawer selection")
    # Read from the original tree, before product source pruning.
    for plugin, resource in (
        ("page-harness", "assets/preview-pick.js"),
        ("workspace-changes", "internal/app/workspace_changes.py"),
        ("artifact", "assets/artifact-upload"),
    ):
        script = (ROOT / "plugins" / plugin / resource).read_bytes()
        if (script in data) != (plugin in product["Plugins"]):
            raise ValueError(f"embedded resource disagrees with product selection: {resource}")


def compile_product(source, output, profile, verify, revision):
    manifest = (PROFILES | FIXTURES)[profile]
    select = ("-manifest", manifest)
    # Replace embed inputs only in the private build copy, after repository checks.
    snapshots = source / ".selected-schemas"
    run(source, "go", "run", "./cmd/gen-plugins", *select, "-product", str(output),
        "-schema-dir", str(snapshots))
    run(source, "go", "run", "./cmd/gen-codingtools", *select)
    product = json.loads((output / "profile.json").read_text())
    if verify or product["Checks"] == "strict":
        for generator in ("gen-plugins", "gen-codingtools"):
            run(source, "go", "run", "./cmd/" + generator, *select, "-check")
        run(source, "go", "test", "./cmd/gen-plugins", "./internal/buildmanifest",
            "./plugins/http/router", "./plugins/mcp/host", "./cmd/grasp/serverschema", "./plugins/agent/api/grants", "./plugins/agent/onboarding")
        # The proxy fixture uses a real upstream and imports optional test helpers.
        run(source, "go", "test", "./plugins/http/handlers", "-run", "^TestPreviewProxySuccess$", "-count=1")
    select_sources(source, product)
    for snapshot in snapshots.glob("*.golden"):
        snapshot.replace(source / "plugins/storage/database/testdata/schema" / snapshot.name)
    snapshots.rmdir()
    # The release directory must have a matching browser manifest even when
    # other plugins have been physically removed from the checkout.
    run(source, "go", "run", "./cmd/gen-errcodes")
    # Rebuild the unit-test schema from the providers left on disk. The
    # generated production graph must still match the original declaration.
    if verify:
        run(source, "go", "run", "./cmd/gen-errcodes", "-check")
        with tempfile.TemporaryDirectory() as trimmed:
            run(source, "go", "run", "./cmd/gen-plugins", *select, "-product", trimmed)
            for name in ("profile.json", "openapi.json"):
                if (Path(trimmed) / name).read_bytes() != (output / name).read_bytes():
                    raise ValueError(f"{name} changed after source pruning")
    deps = run(source, "go", "list", "-deps", "./cmd/grasp", capture=True)
    verify_packages(product, deps)
    if verify:
        remaining = {p.name for p in (source / "plugins").iterdir() if p.is_dir()}
        mismatch = remaining ^ set(product["Plugins"])
        if mismatch:
            raise ValueError(f"plugin directories after pruning differ from selection: {sorted(mismatch)}")
        print(f"ok   {len(remaining)} selected plugin directories, no unselected packages in go list -deps", flush=True)
    (output / "packages.txt").write_text(deps)
    run(source, "go", "build", "-trimpath", "-buildvcs=false",
        "-ldflags", f"-X github.com/cocofhu/grasp/plugins/http/internal/version.commit={revision}",
        "-o", str(output / "grasp"), "./cmd/grasp")
    if verify:
        verify_binary(output / "grasp", product)
        if "ssh-gateway" in product["Plugins"]:
            run(source, "go", "test", "./plugins/ssh-gateway/routes", "-count=1")
        elif profile == "without-ssh-gateway":
            # Compile shared HTTP test fixtures after removing only the optional gateway.
            run(source, "go", "test", "-buildvcs=false", "-count=1", "./cmd/grasp",
                "./plugins/http/handlers", "./plugins/http/router", "./plugins/identity/accounts/internal/keys",
                "-run", "^Test(CompiledSSH|OpenTerminalPassesSandboxTok|SSHKey|GetSSH|SandboxTerminal|"
                "Blob|ApplicationRootHTTPContract|ApplicationStaticAssetsHTTPContract|CompiledEmbedEndpoints)")
        run(source, "go", "test", "./plugins/sandbox/gateway", "./plugins/sandbox/manager",
            "-run", "^Test(NoSelectedHelpersSkipsSSH|ManagerRepairsMissingConfigAfterInjection|LaunchSelectedCodingTools)$")
        run(source, "go", "test", "./cmd/grasp", "./cmd/doctor", "./plugins/http", "./plugins/mcp/host",
            "./plugins/agent/onboarding", "./plugins/conversation/records/api/chatref",
            "./cmd/grasp/serverschema", "./internal/plugintest", "./kernel/...")
        run(source, "go", "test", "./plugins/agent-loop/execution/session", "-count=1",
            "-run", "^Test(ConversationSendExternalizesImages|ConversationTurnDoesNotReplayEarlierMessages|RecheckMembershipBeforeEachDispatch|"
            "HandoffUserMessageFailureRollsBackAndRetriesAfterRestart|HandoffRestoresCommittedPromptBeforeWorkerStarts|"
            "ScopedReferencesSearchAndPrepare|SearchReferences|SearchLaunchReferences)$")
    if "web" in product["Plugins"]:
        web = source / "web"
        run(web, "npm", "ci", "--no-audit", "--no-fund")
        run(web, "npm", "run", "gen:openapi", "--", "--spec", str(output / "openapi.json"))
        if verify:
            run(web, "npx", "vitest", "run", "src/plugins/profile.test.ts", "src/data/settingsNav.test.ts", "src/locales/localeGuard.test.ts",
                "plugins/agent/web/components/agent/AgentCapabilitiesPanel.test.ts",
                "plugins/conversation/web/components/conversation/AppPreviewPanel.test.ts",
                "plugins/conversation/web/contracts/referenceTokens.test.ts",
                "plugins/conversation/web/components/conversation/ReferencePlusMenu.test.ts",
                "plugins/conversation/web/components/conversation/ReferencePickerHost.test.ts",
                "plugins/conversation/web/components/conversation/ConversationPane.references.test.ts",
                "plugins/conversation/web/components/conversation/ConversationPane.queue.test.ts",
                "plugins/conversation/web/views/DashboardView.references.test.ts")
        run(web, "npm", "run", "build")
        if verify and "page-harness" not in product["Plugins"]:
            for chunk in (web / "dist").rglob("*.js"):
                code = chunk.read_bytes()
                if any(path in code for path in (b"/embed/sessions/", b"/embed-api/", b"/embed-ticket")):
                    raise ValueError(f"embedded preview client bundled without page-harness: {chunk}")
        if verify and "ssh-gateway" not in product["Plugins"]:
            for chunk in (web / "dist").rglob("*.js"):
                code = chunk.read_bytes()
                if any(marker in code for marker in (b"/ssh-gateway", b"grasp.sandbox.localIde", b"ssh-remote+")):
                    raise ValueError(f"SSH gateway client bundled without ssh-gateway: {chunk}")
        if verify and "desktop-browser" not in product["Plugins"]:
            for chunk in (web / "dist").rglob("*.js"):
                code = chunk.read_bytes()
                if any(path in code for path in (b"/sandbox-vnc/", b"/sandbox-audio/", b"/desktop/control", b"/desktop/clipboard")):
                    raise ValueError(f"desktop client bundled without desktop-browser: {chunk}")
        if verify and "reference" not in product["Plugins"]:
            for chunk in (web / "dist").rglob("*.js"):
                if b"/references/search" in chunk.read_bytes():
                    raise ValueError(f"unselected reference client in {chunk.name}")
        shutil.copytree(web / "dist", output / "web/dist")
    product["Files"] = {}
    for path in sorted(output.rglob("*")):
        if path.is_file() and path.name != "profile.json":
            with path.open("rb") as file:
                digest = hashlib.sha256()
                while chunk := file.read(1024 * 1024):
                    digest.update(chunk)
                product["Files"][str(path.relative_to(output))] = digest.hexdigest()
    (output / "profile.json").write_text(json.dumps(product, indent=2) + "\n")


def build_smoke(source, product, build, revision):
    """Keep the Docker image, Gateway and runtime tied to this private build."""
    build.mkdir()
    gateway = build / "gateway"
    run(source / "sandbox-gateway/gateway", "go", "build", "-trimpath", "-buildvcs=false",
        "-o", str(gateway), "./cmd/server")
    run(source, "bash", "scripts/build-sandbox-runtime.sh", str(build))
    server_digest = json.loads((product / "profile.json").read_text())["Files"]["grasp"]
    image = build / "image.id"
    run(source, "docker", "build", "--target", "bootstrap", "--iidfile", str(image),
        "--build-arg", "BASE_IMAGE=ubuntu:22.04", "--build-arg", "BOOTSTRAP_BASE=startup-check",
        "--label", "org.opencontainers.image.revision=" + revision,
        "--label", "grasp.test.run=" + secrets.token_hex(16),
        "--label", "grasp.test.server=" + server_digest,
        "--label", "grasp.test.gateway=" + hashlib.sha256(gateway.read_bytes()).hexdigest(),
        "--label", "grasp.test.runtime=" + hashlib.sha256((build / "sandbox-runtime.tgz").read_bytes()).hexdigest(),
        "sandbox-gateway/sandbox")
    return image.read_text().strip()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("profile", choices=sorted(PROFILES | FIXTURES))
    parser.add_argument("--output", required=True, type=Path, help="New directory for the build")
    parser.add_argument("--verify", action="store_true", help="Check generated sources and product contracts")
    parser.add_argument("--smoke", action="store_true", help="Start a Gateway and exercise this product after building")
    args = parser.parse_args()
    output = args.output.resolve()
    if output.exists():
        parser.error(f"output path already exists: {output}")
    output.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(dir=output.parent) as workspace:
        source = Path(workspace) / "src"
        stage = Path(workspace) / "release"
        revision = run(ROOT, "git", "rev-parse", "HEAD", capture=True).strip()
        copy_project(source)
        compile_product(source, stage, args.profile, args.verify or args.smoke, revision)
        if args.smoke:
            # Let the container's postgres user read the bind mount on umask 077 checkouts.
            (source / "deploy/postgres/init.sql").chmod(0o644)
            if (stage / "web/dist").exists():
                run(source / "web", "npx", "playwright", "install", "chromium")
                if not (source / "plugins/desktop-browser").exists():
                    run(source / "web", "npx", "playwright", "test",
                        "e2e/composition-no-desktop.spec.ts", "--project=desktop")
                if not (source / "plugins/artifact").exists():
                    run(source / "web", "npx", "playwright", "test",
                        "e2e/composition-no-artifact.spec.ts", "--project=desktop")
            build = Path(workspace) / "smoke"
            image = build_smoke(source, stage, build, revision)
            try:
                run(source, "python3", "scripts/real-backend-smoke.py", "--build", str(build),
                    "--revision", revision, "--product", str(stage), "--web", "web",
                    "--output", str(output.parent / (args.profile + "-smoke")))
            finally:
                run(source, "docker", "image", "rm", "--no-prune", image)
        stage.rename(output)


if __name__ == "__main__":
    main()
