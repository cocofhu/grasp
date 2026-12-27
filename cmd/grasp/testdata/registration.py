"""Exercise the installed stdio tool as a native client without platform secrets."""
import hashlib
import io
import json
import os
from pathlib import Path
import zipfile


def register_files(client):
    def submit(i, path, operation, **extra):
        args = dict(path=str(path), operation_id=operation, **extra)
        request = dict(jsonrpc="2.0", id=i, method="tools/call",
                       params=dict(name="register_artifact", arguments=args))
        print(json.dumps(request), file=client.stdin, flush=True)

    def receive():
        response = json.loads(client.stdout.readline())
        assert response["jsonrpc"] == "2.0"
        return response

    def receipt(response, name, data):
        result = response["result"]
        assert not result["isError"], result
        file = json.loads(result["content"][0]["text"])
        assert file["name"] == name and file["artifactId"] and file["revision"] >= 1
        assert file["sizeBytes"] == len(data)
        assert file["sha256"] == hashlib.sha256(data).hexdigest()
        return file

    for path in ["../outside", "/etc/hosts", ".", "link", "oversize"]:
        submit(1, path, "invalid")
        assert receive()["result"]["isError"]
    submit(2, "report.txt", "scope", sessionId="wrong")
    assert receive()["result"]["isError"]
    submit(3, "report.txt", "interrupted", name="partial.txt")
    assert receive()["result"]["isError"]

    # A commits, but the response never reaches stdio. B replaces it.
    report = Path("report.txt")
    data = report.read_bytes()
    submit(4, report, "lost")
    assert "error" in receive()
    report.write_bytes(b"second")
    submit(5, report, "B")
    second = receipt(receive(), report.name, b"second")
    assert second["revision"] == 2
    submit(6, report, "lost")
    assert receive()["result"]["isError"]
    report.write_bytes(data)
    submit(7, report.resolve(), "lost")
    first = receipt(receive(), report.name, data)
    assert first["artifactId"] == second["artifactId"] and first["revision"] == 1
    # B must still be current, so a fresh operation C creates exactly v3.
    submit(8, report, "C")
    third = receipt(receive(), report.name, data)
    assert third["artifactId"] == first["artifactId"] and third["revision"] == 3

    # Concurrent first writes have distinct transport IDs and one operation.
    for i in range(10, 18):
        submit(i, report, "parallel", name="parallel.txt")
    responses = [receive() for _ in range(8)]
    assert sorted(r["id"] for r in responses) == list(range(10, 18))
    versions = [receipt(r, "parallel.txt", data) for r in responses]
    assert all(v == versions[0] and v["revision"] == 1 for v in versions)

    archive = io.BytesIO()
    with zipfile.ZipFile(archive, "w") as z:
        z.writestr("note", "hello")
    files = {"page.html": b"<html>ordinary</html>", "guide.md": b"# hello",
             "shot.png": b"\x89PNG\r\n\x1a\n", "files.zip": archive.getvalue()}
    for i, (name, payload) in enumerate(files.items(), 30):
        Path(name).write_bytes(payload)
        submit(i, name, name)
        reply = receive()
        assert receipt(reply, name, payload)["revision"] == 1
    return reply["result"]
