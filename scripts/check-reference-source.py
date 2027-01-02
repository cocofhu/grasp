#!/usr/bin/env python3
"""Install a test-only guide source, exercise both clients, then remove it."""

from pathlib import Path
import runpy
import shutil
import tempfile


BUILD = runpy.run_path(str(Path(__file__).with_name("build-profile.py")))
ROOT = BUILD["ROOT"]
run = BUILD["run"]


def check(source, enabled):
    profile = "plugins/reference/testdata/guide/selected.yaml" if enabled else "profiles/development.yaml"
    run(source, "go", "run", "./cmd/gen-plugins", "-manifest", profile)
    deps = run(source, "go", "list", "-deps", "./cmd/grasp", capture=True)
    web = source / "web"
    registry = (web / "src/plugins/registry.generated.ts").read_text()
    if ("github.com/cocofhu/grasp/plugins/reference/parts/guide" in deps.splitlines()) != enabled:
        raise RuntimeError("guide Go dependencies do not match the selection")
    if ("/reference/web/parts/guide" in registry) != enabled:
        raise RuntimeError("guide Web imports do not match the selection")
    cases = ["src/plugins/profile.test.ts"]
    if enabled:
        run(source, "./scripts/with-test-postgres.sh", "go", "test", "-count=1",
            "./internal/plugintest", "-run", "^TestGuideProduct$")
        # The client consumes the actual search response from the Go test.
        if not (web / "src/plugins/guide-result.json").is_file():
            raise RuntimeError("the guide search did not run")
        cases.append("src/plugins/guide.test.ts")
    run(web, "npx", "--no-install", "vitest", "run", *cases)


def main():
    if not (ROOT / "web/node_modules/.bin/vitest").is_file():
        raise SystemExit("Install the web dependencies with npm ci in web/")
    with tempfile.TemporaryDirectory(prefix="grasp-reference-") as folder:
        source = Path(folder)
        BUILD["copy_project"](source)
        (source / "web/node_modules").symlink_to(ROOT / "web/node_modules", target_is_directory=True)
        plugin = source / "plugins/reference"
        fixture = plugin / "testdata/guide"
        manifest = plugin / "plugin.yaml"
        original = manifest.read_text()
        manifest.write_text(original.replace("parts: [", "parts: [guide, ", 1))
        server = plugin / "parts/guide"
        server.mkdir()
        additions = {
            "guide.go": server / "guide.go",
            "guide.ts": plugin / "web/parts/guide.ts",
            "guide_test.go": source / "internal/plugintest/guide_test.go",
            "guide.test.ts": source / "web/src/plugins/guide.test.ts",
        }
        for name, location in additions.items():
            shutil.copyfile(fixture / name, location)
        check(source, True)
        for location in additions.values():
            location.unlink()
        server.rmdir()
        (source / "web/src/plugins/guide-result.json").unlink()
        manifest.write_text(original)
        check(source, False)
        print("Guide search, selection, versioned read, display and removal passed.")


if __name__ == "__main__":
    main()
