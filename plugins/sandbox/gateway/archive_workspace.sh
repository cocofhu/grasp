#!/usr/bin/env bash
# Read the workspace root and dependency directory names as separate arguments.
set -euo pipefail
# Both mount roots are mandatory. Never walk the parent or its other children.
[[ "$1" == /* && "$1" != / && "$(realpath -e -- "$1")" == "$1" ]]
cd -- "$(dirname -- "$1")"
export WORKSPACE_NAME="${1##*/}"
[[ "$WORKSPACE_NAME" != source && -d source && ! -L source ]]
shift

# Supply an exact NUL-delimited list. tar must not descend into pruned
# directories or interpret file names as options.
workspace_files() {
python3 -I - "$@" <<'PY'
from functools import lru_cache
import hashlib
import os
import stat
import subprocess
import sys

stamp = hashlib.sha256() if sys.argv[1:2] == ["--stamp"] else None
excluded = set(map(os.fsencode, sys.argv[2:] if stamp else sys.argv[1:]))


def emit(path):
    if stamp is None:
        sys.stdout.buffer.write(path + b"\0")
        return
    info = os.lstat(path)
    # Child paths already describe directory membership. Ignore directory
    # timestamps so churn in excluded caches cannot veto a clean archive.
    fields = (info.st_dev, info.st_ino, info.st_mode, info.st_uid, info.st_gid)
    if not stat.S_ISDIR(info.st_mode):
        fields += (info.st_size, info.st_mtime_ns, info.st_ctime_ns)
    stamp.update(path + b"\0" + repr(fields).encode("ascii") + b"\0")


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
        for entry in sorted(entries, key=lambda entry: entry.name) if stamp else entries:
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


for base in (b"source", b"./" + os.environb[b"WORKSPACE_NAME"]):
    if not stat.S_ISDIR(os.lstat(base).st_mode):
        raise SystemExit("invalid archive root")
    emit(base)
    walk(base, base if os.path.lexists(os.path.join(base, b".git")) else None)
if stamp:
    print(stamp.hexdigest())
PY
}

if [[ ${1:-} == --stamp ]]; then
    workspace_files "$@"
else
    # Use stable labels for custom workspace paths. Transform hard link
    # names, never symbolic link targets. Each mount must unpack on its own.
    workspace_files "$@" | tar -czf - --transform='flags=rh;s,^\./[^/]*,workspace,' --no-recursion --null --files-from=-
fi
