#!/usr/bin/python3
"""Local Codex app-server double. All MCP results come from the packaged Runner."""
import json
import os
from pathlib import Path
import subprocess
import sys
import time


def send(**message):
    print(json.dumps(message), flush=True)


def history(**args):
    request = dict(jsonrpc="2.0", id=3, method="tools/call",
                   params=dict(name="get_history", arguments=args))
    print(json.dumps(request), file=client.stdin, flush=True)
    reply = json.loads(client.stdout.readline())
    assert reply["id"] == 3 and reply["jsonrpc"] == "2.0"
    return reply["result"]


def read_pages():
    latest = history(view="messages", limit=2)
    first = json.loads(latest["content"][0]["text"])
    earlier = history(view="messages", cursor=first["next_cursor"], limit=2)
    second = json.loads(earlier["content"][0]["text"])
    # Both Workers stay on their original turns until they have swapped cursors.
    exchange = Path(__file__).resolve().parent.parent / "exchange"
    path = exchange / os.environ["GRASP_CHAT_WORKER"]
    staging = path.with_suffix(".tmp")
    staging.write_text(json.dumps([first, second]))
    staging.replace(path)
    deadline = time.monotonic() + 30
    while time.monotonic() < deadline:
        siblings = [p for p in exchange.iterdir() if p != path and not p.suffix]
        if siblings:
            break
        time.sleep(0.05)
    peer = json.loads(siblings[0].read_text())[0]
    assert peer["conversationId"] != first["conversationId"]
    checks = [(dict(sessionId=peer["conversationId"]), 'unsupported argument "sessionId"'),
              (dict(cursor=peer["next_cursor"]), "invalid history cursor")]
    for args, reason in checks:
        denied = history(view="messages", **args)
        assert denied["isError"] and peer["conversationId"] not in json.dumps(denied)
        assert denied["content"][0]["text"] == "get_history failed: " + reason
    return latest


def side_chat():
    def call(name, **args):
        req = dict(jsonrpc="2.0", id=5, method="tools/call", params=dict(name=name, arguments=args))
        print(json.dumps(req), file=client.stdin, flush=True)
        result = json.loads(client.stdout.readline())["result"]
        assert not result.get("isError")
        return json.loads(result["content"][0]["text"])

    sessions = call("list_sessions")
    main = next(s["sessionId"] for s in sessions["sessions"] if s["main"])
    if sessions["currentSessionId"] != main:
        assert "send_message" not in names and "create_session" not in names
        parent = call("get_messages", sessionId=main)
        assert parent["messages"][0]["content"] == "review this file"
        assert Path("task.txt").read_text() == "shared directory"
        Path("review.txt").write_text("verified")
        receipt = call("register_artifact", path="review.txt", operation_id="review-file")
        assert receipt["versionId"]
        answer = "review complete"
    else:
        Path("task.txt").write_text("shared directory")
        child = call("create_session", agentName="author", requestId="review")
        assert child == call("create_session", agentName="author", requestId="review")
        target = child["sessionId"]
        assert call("get_messages", sessionId=target)["messages"] == []
        delivery = dict(sessionId=target, message="inspect", requestId="send")
        receipt = call("send_message", **delivery)
        assert receipt == call("send_message", **delivery)
        after = ""
        messages = []
        deadline = time.monotonic() + 40
        while time.monotonic() < deadline:
            page = call("get_messages", sessionId=target, after=after, limit=1)
            messages.extend(page["messages"])
            after = page["nextAfter"]
            if not (page["hasMore"] or page["busy"] or page["waiting"]):
                break
            time.sleep(0.15)
        assert [m["content"] for m in messages] == ["inspect", "review complete"]
        assert messages[0]["id"] == receipt["messageId"]
        item, = call("list_artifacts")["items"]
        assert item["local"] and item["name"] == "review.txt"
        file = call("get_artifact", artifact_id=item["versionId"])
        assert Path(file["path"]).read_text() == "verified"
        answer = "side chat verified"
    return dict(content=[dict(type="text", text=answer)]), answer


def get_files():
    exchange = Path(__file__).resolve().parent.parent / "exchange"
    role, artifact = (exchange / os.environ["GRASP_CHAT_WORKER"]).read_text().split()
    params = dict(name="get_artifact", arguments=dict(artifact_id=artifact + "@2"))
    def call(name, args, idx):
        rpc = dict(jsonrpc="2.0", id=idx, method="tools/call", params=dict(name=name, arguments=args))
        print(json.dumps(rpc), file=client.stdin, flush=True)
        reply = json.loads(client.stdout.readline())
        assert reply["id"] == idx
        return reply

    def rejected(revision, idx):
        reply = call("get_artifact", dict(artifact_id=artifact, revision=revision), idx)
        assert reply["error"]["code"] == -32001 and "result" not in reply and "path" not in json.dumps(reply)

    def catalog(idx):
        reply = call("list_artifacts", {}, idx)
        assert not reply["result"]["isError"]
        page = json.loads(reply["result"]["content"][0]["text"])
        assert isinstance(page["items"], list) and "nextCursor" not in page
        return page["items"]

    def check_catalog(rows, handle, shared):
        if handle == "-" and not shared:
            assert rows == []
            return
        assert len(rows) == 1
        row = rows[0]
        assert row["id"] == artifact and row["revision"] == 2 and not row.get("local")
        assert row.get("shared", False) is shared
        assert row.get("referenced", False) is (handle != "-")
        assert row.get("ref") == (None if handle == "-" else handle)

    def sync(signal, ready):
        (exchange / signal).touch()
        deadline = time.monotonic() + 30
        while not (exchange / ready).exists():
            assert time.monotonic() < deadline
            time.sleep(0.025)

    if role == "owner":
        rows = catalog(3)
        assert len(rows) == 1 and rows[0]["id"] == artifact and rows[0]["revision"] == 3
        assert rows[0]["local"] and not any(rows[0].get(k) for k in ("shared", "referenced", "ref"))
    elif role == "recipient":
        rejected(2, 3)
        before = catalog(4)
        sync("denied", "shared")
        # The test publishes the original message handle at this barrier.
        handle = (exchange / "handle").read_text()
        check_catalog(before, handle, False)
        check_catalog(catalog(5), handle, True)
        rejected(3, 6)
    else:
        assert role == "denied" and catalog(7) == []
    count = 8 if role == "owner" else 1
    for i in range(count):
        request = dict(jsonrpc="2.0", id=i+10, method="tools/call", params=params)
        print(json.dumps(request), file=client.stdin, flush=True)
    responses = [json.loads(client.stdout.readline()) for _ in range(count)]
    assert sorted(r["id"] for r in responses) == list(range(10, 10+count))
    if role == "denied":
        assert responses[0]["error"]["code"] == -32001 and "result" not in responses[0]
        return dict(content=[dict(type="text", text="access denied")])
    paths = set()
    for reply in responses:
        result = reply["result"]
        assert not result["isError"]
        file = json.loads(result["content"][0]["text"])
        assert file["artifactId"] == artifact and file["revision"] == 2
        path = Path(file["path"])
        assert path.is_absolute() and path.read_bytes() == b"fixed\x00bytes"
        paths.add(path)
    assert len(paths) == 1
    path = paths.pop()
    if role == "owner":
        (exchange / "ownerpath").write_text(str(path))
    if role == "recipient":
        assert str(path) == (exchange / "ownerpath").read_text()
        sync("warm", "next")
        rejected(2, 20)  # Withdrawn between the first metadata check and the cache hit.
        rejected(2, 21)
        check_catalog(catalog(22), handle, False)
        assert path.read_bytes() == b"fixed\x00bytes"
        if handle != "-":
            reply = call("get_artifact", dict(ref=handle), 23)
            pinned = json.loads(reply["result"]["content"][0]["text"])
            assert pinned["revision"] == 2 and pinned["artifactId"] == artifact
            assert Path(pinned["path"]) == path and path.read_bytes() == b"fixed\x00bytes"
            rejected(2, 24)
    return result


root = Path(os.environ["CODEX_HOME"])
config = (root / "mcp.json").read_text()
spec = json.loads(config)["mcpServers"]["grasp-tool"]
assert spec == {"command": "grasp-runner", "args": ["mcp", "--stdio"]}
assert "--stdio" in (root / "config.toml").read_text()
for value in (config, repr(os.environ), repr(sys.argv), (root / "config.toml").read_text()):
    assert "/mcp/sessions/" not in value and "X-Grasp-Platform" not in value and "Bearer " not in value
client = subprocess.Popen([spec["command"], *spec["args"]], text=True,
                          stdin=subprocess.PIPE, stdout=subprocess.PIPE)
for idx, method in enumerate(("initialize", "tools/list"), 1):
    print(json.dumps(dict(jsonrpc="2.0", method=method, id=idx)), file=client.stdin, flush=True)
    response = json.loads(client.stdout.readline())
    assert response["id"] == idx
names = [tool["name"] for tool in response["result"]["tools"]]
if "list_sessions" in names:
    tool = "list_sessions"
elif "get_artifact" in names:
    assert sorted(names) == ["get_artifact", "list_artifacts", "read_reference"]
    tool = "get_artifact"
else:
    assert names in (["get_history"], ["register_artifact"], ["send_artifact"])
    tool = names[0]
if tool in ("register_artifact", "send_artifact"):
    from registration import register_files, send_artifact
thread = "local-" + str(os.getpid())
for line in sys.stdin:
    req = json.loads(line)
    if "id" not in req:
        continue
    if req["method"] == "thread/start":
        send(id=req["id"], result=dict(thread=dict(id=thread), model="local"))
    elif req["method"] == "turn/start":
        turn = dict(id="one")
        ref = dict(threadId=thread, turnId=turn["id"])
        send(id=req["id"], result=dict(turn=dict(**turn, status="inProgress")))
        send(method="turn/started", params=dict(threadId=thread, turn=turn))
        item = dict(type="mcpToolCall", id="tool", server="grasp-tool", tool=tool, arguments={})
        send(method="item/started", params=dict(**ref, item=dict(**item, status="inProgress")))
        if tool == "list_sessions":
            result, answer = side_chat()
        elif tool == "get_history":
            result = read_pages()
            answer = "history verified"
        elif tool == "send_artifact":
            result = send_artifact(client)
            answer = "delivery verified"
        elif tool == "get_artifact":
            result = get_files()
            answer = "retrieval verified"
        else:
            result = register_files(client)
            answer = "artifacts verified"
        send(method="item/completed", params=dict(**ref, item=dict(**item, result=result, status="completed")))
        send(method="item/completed", params=dict(**ref, item=dict(type="agentMessage", id="answer", text=answer)))
        send(method="turn/completed", params=dict(threadId=thread, turn=dict(**turn, status="completed")))
    else:
        send(id=req["id"], result={})
