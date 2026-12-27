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
os.chdir(os.path.dirname(__file__))
lock = os.open("..", os.O_DIRECTORY)
fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
os.unlink("unpack.py")
os.mkdir("partial")
subprocess.run(["tar", "-C", "partial", *sys.argv[1:]], check=True, pass_fds=(lock,))
os.rename("partial", "ready")
"""

_, phase, root_arg, key, attempt, expected = sys.argv
root = Path(root_arg)
if root == Path("/") or root.resolve() != root or not re.fullmatch("[0-9a-f]{64}", key):
    raise SystemExit("unsafe workspace directory")
if phase == "mkdir":
    root.mkdir(exist_ok=True, parents=True)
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


def stage_for(owner):
    if not re.fullmatch("[A-Z2-7]{26,64}", owner):
        raise SystemExit("invalid restore attempt")
    stage = root / (".grasp-restore-" + key + "-" + owner)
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
    old = stage_for(active)
    if old.exists():
        shutil.rmtree(old)


def prepare():
    if state == "extracting":
        discard()
    if any(root.iterdir()):
        raise SystemExit("refusing to restore over a nonempty workspace")
    stage = stage_for(attempt)
    record("extracting " + attempt)
    stage.mkdir(mode=0o700)
    (stage / "unpack.py").write_text(UNPACK)


def move(source, dest, name):
    # An editor need not hold our lock. RENAME_NOREPLACE also protects
    # edits that arrive during a move or while rolling it back.
    rename = ctypes.CDLL(None, use_errno=True).renameat2
    path = os.fsencode(name)
    if rename(source, path, dest, path, 1) != 0:
        raise OSError(ctypes.get_errno(), "cannot install workspace entry")


def publish():
    stage = stage_for(active)
    ready = stage / "ready"
    if ready.is_symlink() or not ready.is_dir():
        raise SystemExit("incomplete workspace archive")
    if state == "extracting":
        if any(p != stage for p in root.iterdir()):
            raise SystemExit("refusing to restore over a nonempty workspace")
        record("publishing " + active)
    source = os.open(ready, os.O_DIRECTORY | os.O_NOFOLLOW)
    moved = []
    try:
        for name in os.listdir(source):
            before = (ready / name).lstat()
            move(source, root_fd, name)
            moved.append((name, before))
        record("installed")
    except OSError:
        # Undo just this invocation. A replaced or edited entry belongs to
        # the user. Leave an interrupted publication resumable in that case.
        for name, before in reversed(moved):
            after = (root / name).lstat()
            if not os.path.samestat(before, after) or before.st_mtime_ns != after.st_mtime_ns:
                raise
            move(root_fd, source, name)
        if state == "extracting":
            record("extracting " + active)
        raise
    ready.rmdir()
    stage.rmdir()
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
