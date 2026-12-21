"""Apply or retire Grasp's import without replacing sandbox-local notes."""

import hashlib
import json
import os
from pathlib import Path
import sys
import tempfile


suffix = b"@AGENTS.md\n"


def read_state(marker):
    if not marker.is_file() or marker.is_symlink():
        return {}
    try:
        state = json.loads(marker.read_bytes())
    except ValueError:
        # An incomplete or locally edited marker proves no ownership.
        return {}
    return state if isinstance(state, dict) else {}


def digest(data):
    return hashlib.sha256(data).hexdigest()


def unchanged(path, expected):
    if path.is_symlink() or not path.is_file():
        return None
    data = path.read_bytes()
    if digest(data) == expected:
        return data
    return None


def replace(path, data, mode):
    # Replace rather than truncate so a hard link cannot change another file.
    with tempfile.NamedTemporaryFile(dir=path.parent, delete=False) as tmp:
        try:
            os.fchmod(tmp.fileno(), mode)
            tmp.write(data)
            tmp.flush()
            os.replace(tmp.name, path)
        finally:
            Path(tmp.name).unlink(missing_ok=True)


def merge_memory(path, action, expected, previous):
    # Never follow a link or apply a decision to a file edited after the probe.
    if path.is_symlink():
        return {}
    if not path.exists():
        if expected != digest(b""):
            return {}
        with path.open("xb") as f:
            f.write(suffix)
        return {"name": path.name, "memory": digest(suffix)}
    body = unchanged(path, expected)
    if body is None:
        return {}
    if action == "keep":
        # An unmanaged import may be byte-identical to a generated one.
        if previous.get("name") == path.name and previous.get("memory") == expected:
            return previous
        return {}
    notes = body.rstrip(b"\r\n")
    state = {"name": path.name, "ending": body[len(notes):].decode()}
    if action == "prepend":
        result = suffix + b"\n" + body
        state["prepended"] = True
    elif action == "append":
        result = (notes + b"\n\n" if notes else b"") + suffix
    else:
        raise ValueError("invalid AGENTS.md import action")
    replace(path, result, path.stat().st_mode & 0o777)
    state["memory"] = digest(result)
    return state


def restore_memory(path, state):
    body = unchanged(path, state.get("memory"))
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
    replace(path, original, path.stat().st_mode & 0o777)


root = Path(sys.argv[1])
marker = root / sys.argv[2]
action = sys.argv[3]
state = read_state(marker)
# Only server-supplied names may select paths, never the guest's marker.
if action == "withdraw":
    for name in sys.argv[4:]:
        if name == state.get("name"):
            restore_memory(root / name, state)
    agents = root / "AGENTS.md"
    if unchanged(agents, state.get("agents")) is not None:
        agents.unlink()
    if marker.is_file() and not marker.is_symlink():
        marker.unlink()
else:
    name, agents_digest, expected = sys.argv[4:]
    state = merge_memory(root / name, action, expected, state)
    state["agents"] = agents_digest
    replace(marker, json.dumps(state).encode(), 0o600)
