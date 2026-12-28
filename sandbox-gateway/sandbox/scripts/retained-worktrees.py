#!/usr/bin/env python3
"""List retained checkouts, or remove one verified, clean checkout after confirmation."""

import json
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile

ROOT = Path(os.environ.get("WORKSPACE_DIR", "/root/workspace"))
RETAINED = ROOT / ".grasp-spaces" / ".retained"
UUID = re.compile(r"[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}")
GIT_ENV = {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}
GIT_ENV.update(GIT_OPTIONAL_LOCKS="0", GIT_TERMINAL_PROMPT="0", GIT_NO_REPLACE_OBJECTS="1")


def require(ok, reason):
    if not ok:
        sys.exit(reason)


def directory(path):
    require(path.is_dir() and path.resolve(strict=True) == path, f"Unsafe directory: {path!s}")
    return path


def metadata(path):
    require(path.is_file() and not path.is_symlink() and path.stat().st_size <= 1024 * 1024,
            f"Invalid worktree metadata: {path.name}")
    return path.read_text(encoding="utf-8").rstrip("\n")


def git(cwd, *args, output=subprocess.PIPE):
    return subprocess.run(["git", "-c", "core.hooksPath=/dev/null", "-c", "core.fsmonitor=false",
                           "-c", "core.untrackedCache=false", *args], cwd=cwd, env=GIT_ENV,
                          check=True, timeout=240, stdin=subprocess.DEVNULL,
                          stderr=subprocess.DEVNULL, stdout=output).stdout


def describe(tree):
    size = subprocess.check_output(["du", "-sx", "-B1", "--", directory(tree)]).split(b"\t", 1)[0]
    print(f"{int(size)} bytes\t{tree}", flush=True)


def verify(base, tree):
    # Resolve both ends of the registration before running Git in the checkout.
    common = directory(base / ".git")
    link = tree / ".git"
    raw = metadata(link)
    require(raw.startswith("gitdir: "), "Expected a linked worktree.")
    meta = directory(Path(raw[8:]))
    require(meta.parent == common / "worktrees" and metadata(meta / "gitdir") == str(link)
            and metadata(meta / "commondir") == "../..", "Worktree registration changed.")
    record = json.loads(metadata(meta / "grasp.json"))
    require(isinstance(record, dict) and record.get("space") == tree.parent.name
            and isinstance(record.get("branch"), str), "Missing or mismatched Grasp checkout receipt.")
    head = metadata(meta / "HEAD")
    require(re.fullmatch(r"[0-9a-f]{40}|[0-9a-f]{64}", head), "Expected a detached HEAD.")
    branch = "refs/heads/" + record["branch"]
    git(base, "check-ref-format", branch)
    # Never discard a detached commit that the original branch no longer retains.
    git(base, "merge-base", "--is-ancestor", head, branch)
    require(git(tree, "rev-parse", "--show-toplevel").rstrip(b"\n") == os.fsencode(tree),
            "Unexpected worktree path.")
    for name in ("locked", "index.lock", "MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD",
                 "rebase-merge", "rebase-apply", "sequencer", "BISECT_START"):
        require(not os.path.lexists(meta / name), "Worktree locked or a Git operation is in progress.")
    # Reject skip-worktree and assume-unchanged flags, submodules and symlinks.
    with tempfile.TemporaryFile() as output:
        git(tree, "ls-files", "-v", "--stage", output=output)
        output.seek(0)
        require(all(line.startswith(b"H 100") for line in output), "Unsafe index entries.")
    # A normal worktree removal can silently discard ignored files.
    with tempfile.TemporaryFile() as output:
        git(tree, "status", "--porcelain=v1", "--ignored", "--untracked-files=normal",
            "--ignore-submodules=none", output=output)
        require(output.tell() == 0, "Found changes, untracked files or ignored files. Back them up first.")
    st = tree.stat()
    return st.st_dev, st.st_ino, meta, head, branch


def remove(space, repo):
    require(UUID.fullmatch(space) and re.fullmatch(r"[A-Za-z0-9._-]+", repo)
            and repo not in (".", "..", ".git", ".grasp-spaces"), "Expected a full UUID and one repository name.")
    tree = directory(RETAINED / space / repo)
    base = directory(ROOT.with_name("source") / repo)
    describe(tree)
    checked = verify(base, tree)
    print("Stop all writers and back up the checkout before removing it.")
    require(input("Re-enter the full workspace UUID to remove this checkout: ") == space, "Cancelled.")
    require(verify(directory(base), directory(tree)) == checked, "Worktree changed during confirmation.")
    git(base, "worktree", "remove", "--", str(tree))
    print(f"Removed {tree}")


def main(args):
    require(ROOT.is_absolute() and ROOT != Path("/"), "Expected an absolute WORKSPACE_DIR below /.")
    directory(ROOT)
    if not args:
        if not os.path.lexists(RETAINED):
            print("No retained worktrees.")
            return
        for space in sorted(directory(RETAINED).iterdir()):
            require(UUID.fullmatch(space.name), "Unexpected entry in the retained workspace directory.")
            for tree in sorted(directory(space).iterdir()):
                describe(tree)
    elif len(args) == 3 and args[0] == "--remove":
        remove(args[1], args[2])
    else:
        sys.exit("Usage: retained-worktrees.py [--remove WORKSPACE_UUID REPOSITORY_DIRECTORY]")


if __name__ == "__main__":
    try:
        main(sys.argv[1:])
    except (EOFError, KeyboardInterrupt):
        sys.exit("Cancelled.")
    except (OSError, ValueError, RuntimeError, subprocess.SubprocessError):
        sys.exit("Could not verify or remove the checkout. Inspect its Git registration and branch history.")
