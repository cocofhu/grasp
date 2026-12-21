#!/usr/bin/env bash
# Read the workspace root and dependency directory names as separate arguments.
set -euo pipefail
cd -- "$1"
shift

# Supply an exact NUL-delimited list. tar must not descend into pruned
# directories or interpret file names as options.
python3 -I - "$@" <<'PY' | tar -czf - --no-recursion --null --files-from=-
from functools import lru_cache
import os
import stat
import subprocess
import sys

excluded = set(map(os.fsencode, sys.argv[1:]))


def emit(path):
    sys.stdout.buffer.write(path + b"\0")


@lru_cache(maxsize=16)
def tracked(checkout):
    # Query each index once, even in a checkout with many cache directories.
    # Use it only for names. Contents and symlinks come from the working tree.
    patterns = [b":(glob)**/" + name + b"/**" for name in excluded]
    names = subprocess.check_output(
        [b"git", b"-C", checkout, b"ls-files", b"--cached", b"-z", b"--", *patterns]
    )
    tree = {}
    for name in names.split(b"\0"):
        if name:
            node = tree
            for part in name.split(b"/"):
                node = node.setdefault(part, {})
    return tree


def include_tracked(directory, tree):
    for name, children in tree.items():
        path = os.path.join(directory, name)
        try:
            mode = os.lstat(path).st_mode
        except FileNotFoundError:
            continue  # A deletion in the checkout must remain a deletion.
        emit(path)
        if stat.S_ISDIR(mode):
            if os.path.lexists(os.path.join(path, b".git")):
                walk(path, path)
            else:
                include_tracked(path, children)


def walk(directory, checkout=None, admin=False):
    with os.scandir(directory) as entries:
        for entry in entries:
            if not entry.is_dir(follow_symlinks=False):
                emit(entry.path)
                continue
            git = admin or entry.name == b".git"
            root = not git and os.path.lexists(os.path.join(entry.path, b".git"))
            # A clone or linked worktree may itself have a cache name.
            # Never prune loose refs or other Git administration files.
            if not git and not root and entry.name in excluded:
                if checkout:
                    files = tracked(checkout)
                    for part in os.path.relpath(entry.path, checkout).split(b"/"):
                        files = files.get(part, {})
                    if files:
                        emit(entry.path)
                        include_tracked(entry.path, files)
                continue
            emit(entry.path)
            walk(entry.path, entry.path if root else checkout, git)


emit(b".")
walk(b".", b"." if os.path.lexists(b".git") else None)
PY
