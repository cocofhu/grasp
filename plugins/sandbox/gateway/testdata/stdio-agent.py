#!/usr/bin/python3
"""Codex app-server fixture. Use the installed MCP client for every result."""
import json
import os
from pathlib import Path
import subprocess
import sys


def record(event):
    with (Path.home() / "agent-attempts").open("a") as log:
        print(event, file=log)


record("open")
failure = Path.home() / "fail-opens"
if failure.exists() and (remaining := int(failure.read_text())) > 0:
    failure.write_text(str(remaining - 1))
    sys.exit(1)

root = Path(os.environ["CODEX_HOME"])
config = (root / "mcp.json").read_text()
native = (root / "config.toml").read_text()
for source in (config, native, repr(os.environ), repr(sys.argv)):
    assert "synthetic-turn-" not in source and "/mcp/sessions/" not in source
server = json.loads(config)["mcpServers"]["grasp-tool"]
assert set(server) == {"command", "args"}
argv = [server["command"], *server["args"]]
assert argv == ["grasp-runner", "mcp", "--stdio"]
assert "grasp-runner" in native and "--stdio" in native
client = subprocess.Popen(argv, stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True)


def rpc(idx, method, **params):
    print(json.dumps(dict(jsonrpc="2.0", id=idx, method=method, params=params)),
          file=client.stdin, flush=True)
    line = client.stdout.readline()
    if not line:
        sys.exit("MCP transport ended")
    assert "synthetic-turn-" not in line and "/mcp/sessions/" not in line
    response = json.loads(line)
    assert response["id"] == idx and response["jsonrpc"] == "2.0"
    return response


def send(**data):
    print(json.dumps(data), flush=True)


assert rpc(0, "server/discover")["error"]["code"] == -32601
assert rpc(1, "initialize", protocolVersion="2025-06-18")["result"]["capabilities"]["tools"] == {}
assert [t["name"] for t in rpc(2, "tools/list")["result"]["tools"]] == ["get_history"]
assert "error" in rpc(3, "tools/call", name="get_history", arguments={})
worker = os.getppid()
runner = int(Path(f"/proc/{worker}/stat").read_text().rsplit(")", 1)[1].split()[1])
(Path.home() / "stdio-pids.json").write_text(json.dumps([runner, worker, os.getpid(), client.pid]))
thread = "thread-" + str(os.getpid())
number = 0
for line in sys.stdin:
    msg = json.loads(line)
    if "id" not in msg:
        continue
    key = msg["id"]
    method = msg["method"]
    if method in ("thread/start", "thread/resume"):
        if method == "thread/resume":
            thread = msg["params"]["threadId"]
        send(id=key, result=dict(thread=dict(id=thread), model="local"))
    elif method == "turn/start":
        record("prompt")
        number += 1
        turn = str(number)
        ref = dict(threadId=thread, turnId=turn)
        send(id=key, result=dict(turn=dict(id=turn, status="inProgress")))
        send(method="turn/started", params=dict(threadId=thread, turn=dict(id=turn)))
        call = dict(type="mcpToolCall", id="item-"+turn, server="grasp-tool", tool="get_history", arguments={})
        send(method="item/started", params=dict(**ref, item=dict(**call, status="inProgress")))
        assert "error" in rpc(4, "tools/call", name="send_artifact", arguments={})
        reply = rpc(5, "tools/call", name="get_history", arguments={})
        if "error" in reply:
            # The interrupted request must never receive a successful tool result.
            continue
        result = reply["result"]
        assert not result.get("isError")
        text = result["content"][0]["text"]
        send(method="item/completed", params=dict(**ref, item=dict(**call, status="completed", result=result)))
        send(method="item/completed", params=dict(**ref, item=dict(id="answer-"+turn, type="agentMessage", text=text)))
        send(method="turn/completed", params=dict(threadId=thread, turn=dict(id=turn, status="completed")))
    elif method == "turn/interrupt":
        send(id=key, result={})
        send(method="turn/completed", params=dict(threadId=thread, turn=dict(id=turn, status="interrupted")))
    else:
        send(id=key, result={})
