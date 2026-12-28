"""Verify both directions on the same live resources before and after each takeover."""

import base64
from contextlib import closing
import hashlib
import json
import re
import subprocess

from backend_probe import SAFE_ENV
from e2b_drill import require
from startup_probe import conversation_request, start_conversation


def probe_turn(binary, run, other):
    entry = run.entry
    fixture = dict(config=str(entry.config), identity=entry.identity, source=run.session, marker=run.marker,
                   sibling=run.sibling, otherSource=other.session, otherSibling=other.sibling,
                   otherRunner=other.entry.settings["server"]["mcp_advertise"], seed=not run.target)
    env = dict(SAFE_ENV, HOME=str(entry.work), GRASP_V5_PROBE="1", GRASP_REDIS_URL=entry.env["GRASP_REDIS_URL"])
    env[run.pool.key] = run.pool.secret
    result = subprocess.run([binary, "-test.run=^TestLiveEntryIsolation$", "-test.v"], cwd=entry.work, env=env,
                            input=json.dumps(fixture), text=True, timeout=120, capture_output=True)
    ids = re.findall(r"^V5 target ([a-zA-Z0-9_-]+)$", result.stdout, re.M)
    if result.returncode or "--- PASS: TestLiveEntryIsolation " not in result.stdout or len(ids) != 1:
        # Never forward raw process logs. They may include request bodies or local DSNs.
        lines = re.findall(r"v5_live_linux_test.go:(\d+):", result.stdout)
        raise RuntimeError(f"{entry.db} live turn probe failed or skipped at lines {lines}")
    require(run.target in (None, ids[0]), "side chat retry created a second target")
    run.target = ids[0]


def check_database(a, b):
    require(a.identity != b.identity and a.db != b.db, "shared business installation")
    row = a.sql(f"select current_user,current_database(),has_database_privilege(current_user,'{b.db}','CONNECT')")
    require(row == f"{a.db}|{a.db}|f", "unexpected database owner or cross-database access")


def check_http(run, other):
    entry = run.entry
    projects = entry.call("/api/projects")["projects"]
    require([(p["id"], p["name"]) for p in projects] == [(run.project, "Twin")], "wrong project catalog")
    source = "/api/conversations/" + run.session
    target = "/api/conversations/" + run.target
    sibling = "/api/conversations/" + run.sibling
    for path in (source, target, sibling):
        row = entry.call(path)
        require(row["id"] == path.split("/")[-1] and row["projectId"] == run.project, "wrong conversation")
    for path in (target, sibling):
        history = entry.call(path + "/messages")["messages"]
        require(history and history[0]["content"] == run.marker and other.marker not in json.dumps(history)
                and sum(item.get("content") == run.marker for item in history) == 1, "wrong side chat delivery")
    artifacts = entry.call(source + "/artifacts")
    require(len(artifacts) == 1 and artifacts[0]["name"] == "twin.txt", "missing local artifact")
    artifact = artifacts[0]["id"]
    require(artifact and run.artifact in (None, artifact), "local artifact changed")
    run.artifact = artifact
    for path in (target, sibling):
        shared = entry.call(path + "/artifacts")
        require(len(shared) == 1 and shared[0]["id"] == artifact, "side chat artifact differs from parent")
    path = "/api/artifacts/" + artifact + "/raw?revision=1"
    require(entry.call(path, raw=True) == run.marker.encode(), "wrong artifact revision bytes")
    # Requests use a valid login from the receiving installation, then a foreign cookie.
    entry.call("/api/conversations", conversation_request(other.project), (403, 404))
    for path in ("/api/conversations/" + other.session, "/api/conversations/" + other.session + "/artifacts",
                 "/api/conversations/" + other.target + "/messages", "/api/conversations/" + other.sibling + "/messages"):
        entry.call(path, expected=(403, 404))
    response = entry.session.get(other.entry.url + "/api/auth/me", headers={"Origin": other.entry.url},
                                 timeout=10, allow_redirects=False)
    require(response.status_code == 401, "foreign login accepted")


def check_cache(cache, markers):
    channels = {f"grasp:{identity}:conversation".encode() for identity in markers}
    require(len(channels) == 2 and set(cache.pubsub_channels()) == channels, "wrong Redis subscriptions")
    coords = [base64.urlsafe_b64encode(value).rstrip(b"=") for value in (b"v5-session", b"v5-turn")]
    keys = {b":".join([f"grasp:{key}:conversation:delta".encode(), *coords]): marker.encode()
            for key, marker in markers.items()}
    require(set(cache.scan_iter()) == set(keys), "unexpected Redis key set")
    for key, marker in keys.items():
        require(cache.hgetall(key) == {b"1": marker} and 0 < cache.ttl(key) <= 86400, "wrong Redis delta or TTL")


def check_bucket(client, markers):
    bucket = "grasp-test"
    pages = client.get_paginator("list_objects_v2").paginate(Bucket=bucket)
    keys = {row["Key"] for page in pages for row in page.get("Contents", [])}
    require(len(markers) == 2 and {key.split("/")[0] for key in keys} == set(markers), "unexpected object prefix")
    for owner, marker in markers.items():
        prefix = owner + "/"
        paths = {key.removeprefix(prefix) for key in keys if key.startswith(prefix)}
        digest = hashlib.sha256(marker.encode()).hexdigest()
        payload = f"payloads/sha256/{digest[:2]}/{digest}"
        require(payload in paths and "installation" in paths and any(p.startswith("bootstrap/sha256/") for p in paths),
                "missing installation, bootstrap or artifact payload")
        for path in paths:
            with closing(client.get_object(Bucket=bucket, Key=prefix + path)["Body"]) as stream:
                data = stream.read()
            if path == "installation":
                require(data == ("grasp/" + owner).encode(), "wrong installation marker")
            else:
                sha = hashlib.sha256(data).hexdigest()
                require(path == f"payloads/sha256/{sha[:2]}/{sha}" or re.fullmatch(r"bootstrap/sha256/[0-9]+/" + sha, path),
                        "wrong object key or digest")
            require(all(value.encode() not in data for key, value in markers.items() if key != owner),
                    "foreign marker in object")
        print(f"ok   installation={owner[:8]} scoped objects={len(paths)}", flush=True)


def verify(binary, left, right, cache, objects):
    pairs = [(left, right), (right, left)]
    for run, other in pairs:
        check_database(run.entry, other.entry)
        if not run.sibling:
            run.sibling = start_conversation(run.entry.call, run.project)["id"]
    for run, other in pairs:
        probe_turn(binary, run, other)
    for run, other in pairs:
        check_http(run, other)
    for run, other in pairs:
        run.entry.call("/api/artifacts/" + other.artifact + "/raw?revision=1", expected=(403, 404))
    markers = {run.entry.identity: run.marker for run in (left, right)}
    check_cache(cache, markers)
    check_bucket(objects, markers)
    print("ok   two roles, HTTP, scoped grants, discovery, side chat creation, polling and shared artifacts, Redis and MinIO", flush=True)
