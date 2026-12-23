#!/usr/bin/env python3
"""Assemble plugin YAML directly from Git, without running code from the tree being compared."""

from collections import defaultdict
from pathlib import PurePosixPath
import subprocess
import sys
import textwrap


DOCUMENT = "plugins/http/openapi/document.yaml"


def git(*args, data=None):
    return subprocess.check_output(["git", *args], input=data, text=True)


def bundle(commit):
    def read(path):
        return git("cat-file", "blob", f"{commit}:{path}").rstrip("\n") + "\n"

    paths = []
    groups = defaultdict(list)
    files = git("ls-tree", "-r", "-z", "--name-only", commit, "--", "plugins/")
    for name in files.split("\0"):
        file = PurePosixPath(name)
        if len(file.parts) != 5 or file.parts[2] != "openapi" or file.suffix != ".yaml":
            continue
        if file.parts[3] == "paths":
            paths.append(file)
        elif file.parts[3] == "components":
            if not file.stem.isascii() or not file.stem.isalpha():
                raise ValueError(f"Invalid OpenAPI component group {file}")
            groups[file.stem].append(file)

    if not paths or not groups:
        raise ValueError(f"Missing plugin OpenAPI sources in {commit}")
    chunks = [read(DOCUMENT), "paths:\n"]
    chunks.extend(textwrap.indent(read(path), "  ") for path in paths)
    chunks.append("components:\n")
    for name, files in sorted(groups.items()):
        chunks.append(f"  {name}:\n")
        chunks.extend(textwrap.indent(read(file), "    ") for file in files)
    return "".join(chunks)


def legacy_snapshot(document):
    # Supply the unchanged base checker with a virtual legacy layout for the
    # migration PR only. The workflow redirects all writes to temporary objects.
    blob = git("hash-object", "-w", "--stdin", data=document).strip()
    server = git("mktree", data=f"100644 blob {blob}\topenapi.yaml\n").strip()
    tree = git("mktree", data=f"040000 tree {server}\tserver\n").strip()
    return git("-c", "user.name=oasdiff", "-c", "user.email=oasdiff@example.invalid",
               "commit-tree", tree, "-m", "OpenAPI compatibility input")


if __name__ == "__main__":
    spec = bundle(sys.argv[1])
    sys.stdout.write(legacy_snapshot(spec) if sys.argv[2:] == ["--legacy"] else spec)
