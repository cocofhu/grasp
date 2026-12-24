"""Guard a file release with a read-only mount in the guest namespace."""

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

# The receipt must not enter the archive. A retry may only undo its own
# read-only transition, never a mount supplied read-only by the operator.
receipt = root.with_name(root.name + ".grasp-release")
lock = os.open(root.parent, os.O_RDONLY | os.O_DIRECTORY)
try:
    fcntl.flock(lock, fcntl.LOCK_EX)
    if receipt.is_symlink():
        raise SystemExit("unsafe release receipt")
    owner = receipt.read_text() if receipt.exists() else ""
    if action == "thaw" and not owner:
        sys.exit(0)
    if owner and owner != key:
        raise SystemExit("workspace has another release")
    paths = []
    with open("/proc/self/mountinfo", "rb") as mounts:
        for line in mounts:
            raw = re.sub(rb"\\([0-7]{3})", lambda m: bytes([int(m[1], 8)]), line.split()[4])
            mount = Path(os.fsdecode(raw))
            if mount == root or root in mount.parents:
                paths.append(mount)
    if paths != [root]:
        raise SystemExit("workspace requires a dedicated mount without nested mounts")
    readonly = bool(os.statvfs(root).f_flag & os.ST_RDONLY)
    if action == "seal":
        if not owner:
            if readonly:
                raise SystemExit("workspace already read-only")
            with receipt.open("x") as marker:
                marker.write(key)
        if not readonly:
            # MS_REMOUNT | MS_BIND fails with EBUSY for open writers. Unlike
            # a new bind over the directory it covers existing cwd/dirfds.
            subprocess.run(["mount", "-o", "remount,bind,ro", "--", root], check=True)
        if not os.statvfs(root).f_flag & os.ST_RDONLY:
            raise SystemExit("workspace is still writable")
    elif action == "thaw":
        if readonly:
            subprocess.run(["mount", "-o", "remount,bind,rw", "--", root], check=True)
        receipt.unlink()
    else:
        raise SystemExit("invalid workspace operation")
finally:
    os.close(lock)
