"""Seal the source and task mounts under one release receipt."""

import fcntl
import os
from pathlib import Path
import re
import subprocess
import sys

_, action, directory, key = sys.argv
root = Path(directory)
if not root.is_absolute() or root == Path("/") or root.resolve() != root or not root.is_dir():
    raise SystemExit("unsafe workspace mount")
roots = (root, root.with_name("source"))
if roots[0] == roots[1] or roots[1].resolve() != roots[1]:
    raise SystemExit("unsafe source mount")


def readonly(path):
    return bool(os.statvfs(path).f_flag & os.ST_RDONLY)


def verify_mounts():
    paths = []
    with open("/proc/self/mountinfo", "rb") as mounts:
        for line in mounts:
            raw = re.sub(rb"\\([0-7]{3})", lambda m: bytes([int(m[1], 8)]), line.split()[4])
            mount = Path(os.fsdecode(raw))
            if any(mount == path or path in mount.parents for path in roots):
                paths.append(mount)
    if sorted(paths) != sorted(roots):
        raise SystemExit("workspace and source each require a dedicated mount without nested mounts")


# Before the first remount validate both paths. The caller can withdraw a
# partial seal using the same key, including after losing the SSH response.
receipt = root.with_name(root.name + ".grasp-release")
lock = os.open(root.parent, os.O_RDONLY | os.O_DIRECTORY)
try:
    fcntl.flock(lock, fcntl.LOCK_EX)
    if receipt.is_symlink() or action not in ("seal", "thaw"):
        raise SystemExit("unsafe release request")
    owner = receipt.read_text() if receipt.exists() else ""
    seal = action == "seal"
    if not seal and not owner:
        sys.exit(0)
    if owner and owner != key:
        raise SystemExit("workspace has another release")
    verify_mounts()
    if not owner:
        if any(map(readonly, roots)):
            raise SystemExit("workspace or source already read-only")
        with receipt.open("x") as marker:
            marker.write(key)
    for path in roots:
        if readonly(path) != seal:
            # A bind remount covers existing cwd/dirfds and rejects open writers.
            mode = "ro" if seal else "rw"
            subprocess.run(["mount", "-o", "remount,bind," + mode, "--", path], check=True)
        if readonly(path) != seal:
            raise SystemExit("could not change workspace mount access")
    if not seal:
        receipt.unlink()
finally:
    os.close(lock)
