"""Publish a verified file recovery point without replacing newer guest files."""

import os
from pathlib import Path
import shutil
import sys
import tempfile

_, phase, root_arg, key = sys.argv
root = Path(root_arg)
if root.resolve() != root or not root.is_dir():
    raise SystemExit("unsafe workspace directory")

# The receipt lives outside the folder, so it cannot enter the next backup.
receipt = root.with_name(root.name + ".grasp-restore-" + key)
stage = root / (".grasp-restore-" + key)
if receipt.is_symlink() or stage.is_symlink():
    raise SystemExit("unsafe restore path")
state = receipt.read_text() if receipt.exists() else ""


def record(value):
    with tempfile.NamedTemporaryFile(mode="w", dir=root.parent, delete=False) as f:
        tmp = f.name
        f.write(value)
        f.flush()
        os.fsync(f.fileno())
    os.replace(tmp, receipt)


def publish():
    # Keep the workspace root inode intact for mounted volumes and open shells.
    # Each move stays on this filesystem. If interrupted, only files still in
    # the private stage remain to be moved.
    if stage.exists():
        for child in stage.iterdir():
            dest = root / child.name
            if os.path.lexists(dest):
                raise SystemExit("existing workspace file blocks restore")
            child.rename(dest)
        stage.rmdir()
    record("installed")


if state == "installed":
    print("installed")
elif state == "publishing":
    publish()
    print("installed")
elif phase == "prepare":
    if state == "extracting" and stage.exists():
        shutil.rmtree(stage)
    if any(root.iterdir()):
        raise SystemExit("refusing to restore over a nonempty workspace")
    record("extracting")
    stage.mkdir(mode=0o700)
elif phase == "publish" and state == "extracting" and stage.is_dir():
    record("publishing")
    publish()
else:
    raise SystemExit("unexpected workspace recovery state")
