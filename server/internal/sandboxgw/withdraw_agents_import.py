"""Retire only unchanged files from the last AGENTS.md injection."""

import hashlib
import json
import os
from pathlib import Path
import sys
import tempfile


def unchanged(path, digest):
    if path.is_symlink() or not path.is_file():
        return None
    data = path.read_bytes()
    if hashlib.sha256(data).hexdigest() == digest:
        return data
    return None


def restore_memory(path, state):
    body = unchanged(path, state.get("memory"))
    suffix = b"@AGENTS.md\n"
    if body is None:
        return
    ending = state.get("ending")
    if ending is None:
        if body == suffix:
            path.unlink()
        return
    if not isinstance(ending, str) or ending.strip("\r\n"):
        return
    if state.get("prepended") and body.startswith(suffix + b"\n"):
        original = body[len(suffix) + 1:]
    elif body.endswith(suffix):
        original = body[:-len(suffix)].rstrip(b"\r\n") + ending.encode()
    else:
        return
    # Replace rather than truncate so a hard link cannot change another file.
    with tempfile.NamedTemporaryFile(dir=path.parent, delete=False) as tmp:
        os.fchmod(tmp.fileno(), path.stat().st_mode & 0o777)
        tmp.write(original)
    os.replace(tmp.name, path)


root = Path(sys.argv[1])
marker = root / sys.argv[2]
if marker.is_file() and not marker.is_symlink():
    state = json.loads(marker.read_bytes())
    # Only the server-supplied list may select paths, never the guest's marker.
    for name in sys.argv[3:]:
        if name == state.get("name"):
            restore_memory(root / name, state)
    agents = root / "AGENTS.md"
    if unchanged(agents, state.get("agents")) is not None:
        agents.unlink()
    marker.unlink()
