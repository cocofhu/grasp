"""Publish a verified file recovery point without replacing newer guest files."""

import ctypes
import fcntl
import os
from pathlib import Path
import re
import shutil
import sys
import tempfile

# Keep stdin available for the archive. The private, single-use extractor
# holds the same lock as prepare and publish, including while tar is running.
UNPACK = """
import fcntl, os, subprocess, sys
from pathlib import Path
stage = Path(__file__).parent
source = stage.parents[1] / "source" / stage.name
lock = os.open(stage.parent, os.O_DIRECTORY | os.O_NOFOLLOW)
fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
os.unlink(__file__)
# GNU tar applies each -C to the following member. Extract once, directly
# into a private directory on each destination mount, even for large repos.
args = ["tar", *sys.argv[1:]]
for path, label in ((stage, "workspace"), (source, "source")):
    if path.is_symlink():
        raise SystemExit("unsafe restore path")
    (path / "partial").mkdir()
    args.extend(["-C", path / "partial", label])
subprocess.run(args, check=True, pass_fds=(lock,))
for path, label in ((source, "source"), (stage, "workspace")):
    (path / "partial" / label).rename(path / "ready")
    (path / "partial").rmdir()
"""

_, phase, root_arg, key, attempt, expected = sys.argv
root = Path(root_arg)
if root == Path("/") or root.resolve() != root or not re.fullmatch("[0-9a-f]{64}", key):
    raise SystemExit("unsafe workspace directory")
roots = (root.with_name("source"), root)
if roots[0] == root or roots[0].resolve() != roots[0]:
    raise SystemExit("unsafe source directory")
if phase == "mkdir":
    for dest in roots:
        dest.mkdir(exist_ok=True, parents=True, mode=0o700)
# Lock the stable mount inode, since each receipt update replaces its inode.
root_fd = os.open(root, os.O_DIRECTORY | os.O_NOFOLLOW)
try:
    fcntl.flock(root_fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
except BlockingIOError:
    raise SystemExit("workspace restore is busy")

receipt = root.with_name(root.name + ".grasp-restore-" + key)
if receipt.is_symlink():
    raise SystemExit("unsafe restore receipt")
state, _, active = (receipt.read_text() if receipt.exists() else "").partition(" ")


def stage_for(dest, owner):
    if not re.fullmatch("[A-Z2-7]{26,64}", owner):
        raise SystemExit("invalid restore attempt")
    stage = dest / (".grasp-restore-" + key + "-" + owner)
    if stage.is_symlink():
        raise SystemExit("unsafe restore path")
    return stage


def record(value):
    with tempfile.NamedTemporaryFile(mode="w", dir=root.parent, delete=False) as f:
        tmp = f.name
        f.write(value)
        f.flush()
        os.fsync(f.fileno())
    try:
        os.replace(tmp, receipt)
    finally:
        Path(tmp).unlink(missing_ok=True)


def discard():
    for dest in roots:
        old = stage_for(dest, active)
        if old.exists():
            shutil.rmtree(old)


def prepare():
    if state == "extracting":
        discard()
    if any(any(dest.iterdir()) for dest in roots):
        raise SystemExit("refusing to restore over a nonempty workspace")
    stages = [stage_for(dest, attempt) for dest in roots]
    record("extracting " + attempt)
    for stage in stages:
        stage.mkdir(mode=0o700)
    (stage_for(root, attempt) / "unpack.py").write_text(UNPACK)


def move(source, dest, name):
    # An editor need not hold our lock. RENAME_NOREPLACE also protects
    # edits that arrive during a move or while rolling it back.
    rename = ctypes.CDLL(None, use_errno=True).renameat2
    path = os.fsencode(name)
    if rename(source, path, dest, path, 1) != 0:
        raise OSError(ctypes.get_errno(), "cannot install workspace entry")


def publish():
    # Check both mounts before publishing either. A single receipt covers
    # both, so an interrupted publish resumes only the remaining moves.
    pending = []
    for dest in roots:
        stage = stage_for(dest, active)
        ready = stage / "ready"
        if ready.is_symlink() or not ready.is_dir():
            raise SystemExit("incomplete workspace archive")
        if state == "extracting" and any(p != stage for p in dest.iterdir()):
            raise SystemExit("refusing to restore over a nonempty workspace")
        flags = os.O_DIRECTORY | os.O_NOFOLLOW
        pending.append((os.open(ready, flags), os.open(dest, flags), ready))
    if state == "extracting":
        record("publishing " + active)
    moved = []
    try:
        for src, dst, ready in pending:
            for name in os.listdir(src):
                before = os.stat(name, dir_fd=src, follow_symlinks=False)
                move(src, dst, name)
                moved.append((src, dst, name, before))
        record("installed")
    except OSError:
        # Undo just this invocation. Never overwrite concurrent edits.
        for src, dst, name, before in reversed(moved):
            after = os.stat(name, dir_fd=dst, follow_symlinks=False)
            if not os.path.samestat(before, after) or before.st_mtime_ns != after.st_mtime_ns:
                raise
            move(dst, src, name)
        if state == "extracting":
            record("extracting " + active)
        raise
    for _, _, ready in pending:
        ready.rmdir()
        ready.parent.rmdir()
    print("installed")


if phase == "mkdir":
    print(active or "empty")
elif state == "installed":
    print("installed")
elif phase == "discard":
    if state == "extracting" and active == attempt:
        discard()
elif phase == "prepare" and expected != (active or "empty"):
    # A late prepare may only supersede the attempt it actually observed.
    raise SystemExit("workspace restore attempt changed")
elif phase == "prepare" and state in ("", "extracting"):
    prepare()
elif phase == "prepare" and state == "publishing":
    publish()
elif phase == "publish" and attempt == active and state in ("extracting", "publishing"):
    publish()
else:
    raise SystemExit("workspace restore attempt changed")
