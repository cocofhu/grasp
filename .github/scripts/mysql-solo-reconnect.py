#!/usr/bin/env python3
"""Supplement the standard MySQL Run restart test with a persisted Solo session."""

import argparse
import base64
from contextlib import contextmanager
from datetime import datetime, timezone
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import re
import secrets
import shlex
import signal
import socket
import subprocess
import sys
import tempfile
import time
from types import SimpleNamespace
from urllib.error import HTTPError
from urllib.parse import quote, urlsplit
from urllib.request import HTTPCookieProcessor, Request


ISSUE = "https://github.com/cocofhu/grasp/issues/1589"
SHA = re.compile(r"[0-9a-f]{40}")
DIGEST = re.compile(r"[0-9a-f]{64}")
NAME = re.compile(r"[A-Za-z0-9][A-Za-z0-9_.-]{0,127}")
MYSQL_IMAGE = re.compile(r"(?:docker\.io/library/)?mysql:8\.4@sha256:[0-9a-f]{64}")
MYSQL_ERROR = ("1292", "started_at", "0000-00-00")
RUN_POST = re.compile(r"\bPOST /api/workflows/[^/\s]+/runs:\s+[45][0-9]{2}\b")
USER = "e2e-admin"
PASSWORD = "fixture-agent-test-password"


class CheckFailed(RuntimeError):
    """A controlled diagnostic that contains no raw service, SQL, or tool output."""


def require(condition, message):
    if not condition:
        raise CheckFailed(message)


def read_json(path):
    return json.loads(path.read_text(encoding="utf-8"))


def write_json(path, value):
    path.write_text(json.dumps(value, indent=2, sort_keys=True) + "\n", encoding="utf-8")


def command(*argv, env=None):
    return subprocess.run(argv, env=env, capture_output=True, text=True,
                          check=True, timeout=30).stdout.strip()


def digest(path):
    with path.open("rb") as source:
        return hashlib.file_digest(source, "sha256").hexdigest()


def verify_source(checkout, revision):
    require(SHA.fullmatch(revision), "Product revisions must be full lowercase Git SHAs.")
    require(command("git", "-C", checkout, "rev-parse", "HEAD") == revision,
            "Product checkout differs from its requested commit.")
    command("git", "-C", checkout, "diff", "--quiet", "HEAD", "--")
    return command("git", "-C", checkout, "rev-parse", "HEAD^{tree}")


def verify_binary(binary, revision):
    metadata = command("go", "version", "-m", binary)
    settings = dict(line.strip().split("=", 1) for line in metadata.splitlines()
                    if line.strip().startswith("build\tvcs.") and "=" in line)
    require(settings.get("build\tvcs.revision") == revision and
            settings.get("build\tvcs.modified") == "false",
            "Server binary lacks the requested clean Go VCS build revision.")
    return digest(binary)


def mysql_fixture(path):
    require(path.stat().st_mode & 0o077 == 0, "MySQL fixture settings must be private.")
    settings = read_json(path)
    for field in ("container", "username", "password", "database"):
        require(isinstance(settings.get(field), str) and NAME.fullmatch(settings[field]),
                "MySQL fixture settings require safe synthetic identifiers and credentials.")
    require(re.fullmatch(r"[A-Za-z_][A-Za-z0-9_]{0,63}", settings["database"]),
            "MySQL fixture database must be a simple, dedicated schema name.")
    port = settings.get("port")
    require(type(port) is int and 1 <= port <= 65535, "Invalid MySQL loopback port.")
    require(isinstance(settings.get("image"), str) and MYSQL_IMAGE.fullmatch(settings["image"]),
            "Supply a digest-pinned official MySQL 8.4 image.")
    return settings


def mysql_state(settings, *, empty=False):
    image, ports = command("docker", "inspect", "--type", "container", "--format",
                           "{{.Config.Image}}\t{{json .NetworkSettings.Ports}}",
                           settings["container"]).split("\t", 1)
    require(image == settings["image"], "Running MySQL image differs from the pinned image.")
    require({"HostIp": "127.0.0.1", "HostPort": str(settings["port"])}
            in (json.loads(ports).get("3306/tcp") or []), "MySQL fixture port is not bound on loopback.")
    sql = ("SELECT VERSION(), @@server_uuid, @@GLOBAL.sql_mode, @@SESSION.sql_mode, "
           "DATABASE(), (SELECT COUNT(*) FROM information_schema.tables WHERE TABLE_SCHEMA=DATABASE())")
    output = command("docker", "exec", "--env", "MYSQL_PWD", settings["container"], "mysql",
                     "--protocol=tcp", "-h", "127.0.0.1", "-u", settings["username"],
                     "--database", settings["database"], "--batch", "--skip-column-names",
                     "-e", sql, env={**os.environ, "MYSQL_PWD": settings["password"]})
    version, instance, global_mode, session_mode, database, table_count = output.split("\t")
    require(re.fullmatch(r"8\.4\.[0-9]+(?:[-.A-Za-z0-9]*)?", version),
            "The running MySQL version is outside 8.4.")
    require(re.fullmatch(r"[0-9a-f-]{36}", instance) and database == settings["database"],
            "MySQL fixture instance or database identifier did not match.")
    modes = {"global": sorted(global_mode.split(",")), "session": sorted(session_mode.split(","))}
    for mode in modes.values():
        require("NO_ZERO_DATE" in mode and {"STRICT_TRANS_TABLES", "STRICT_ALL_TABLES"}.intersection(mode),
                "MySQL fixture must retain strict zero-date validation.")
    require(not empty or table_count == "0", "Use an empty, dedicated MySQL fixture database.")
    return {"version": version, "instance": instance, "database": database, "mode": modes, "image": image}


def observation(path, main_sha, release_sha):
    result = {"status": "not_supplied", "known_issue": ISSUE}
    if path is None:
        return result
    require(SHA.fullmatch(main_sha) and SHA.fullmatch(release_sha), "Standard evidence requires full product revisions.")
    request = read_json(path / "request.json")
    sources = read_json(path / "sources.json")
    require(request.get("suite") == "restart" and request.get("driver") == "mysql",
            "Standard evidence is not from the restart/MySQL job.")
    for version, sha in (("main", main_sha), ("release", release_sha)):
        require(request["requested"][version] == sha and sources[version]["sha"] == sha,
                "Standard evidence does not match the requested source revisions.")
    stage, = [stage for stage in read_json(path / "stages.json") if stage["name"] == "restart-reattach"]
    require(stage["status"] in ("blocked", "failed", "passed"),
            "Standard evidence has an unexpected restart stage status.")
    result.update(status=stage["status"], run_id=request["run_id"], attempt=request["attempt"],
                  stage="restart-reattach")
    if stage["status"] == "blocked":
        return result
    trace = path / "restart.jsonl"
    if not trace.is_file():
        require(stage["status"] == "failed", "A passing standard restart requires test JSONL evidence.")
        result["status"] = "failed_unclassified"
        return result
    rows = [json.loads(line) for line in trace.read_text(encoding="utf-8").splitlines() if line]
    test_rows = [row for row in rows if row.get("Test") == "TestRestartReattach"]
    if stage["status"] == "passed":
        require(any(row.get("Action") == "pass" for row in test_rows),
                "Standard restart stage lacks a TestRestartReattach pass.")
        return result
    compose = path / "restart-artifacts" / "compose.log"
    if (any(row.get("Action") == "fail" for row in test_rows)
            and any(RUN_POST.search(row.get("Output", "")) for row in test_rows)
            and compose.is_file()
            and any(all(marker in line for marker in MYSQL_ERROR)
                    for line in compose.read_text(encoding="utf-8", errors="replace").splitlines())):
        result.update(status="failed_at_run_creation_1589", restart="not_reached")
    else:
        result["status"] = "failed_unclassified"
    return result


# The fixture uses an authenticated, local WebSocket. Keep its limited client
# next to the acceptance logic so the hosted job needs no extra downloads.
class ChatSocket:
    MAGIC = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
    MAX_MESSAGE = 1024 * 1024

    def __init__(self, conn, stream):
        self.conn = conn
        self.stream = stream

    def read_exact(self, size):
        payload = self.stream.read(size)
        if len(payload) != size:
            raise EOFError
        return payload

    def pong(self, payload):
        mask = secrets.token_bytes(4)
        masked = bytes(value ^ mask[index % 4] for index, value in enumerate(payload))
        self.conn.sendall(bytes((0x8A, 0x80 | len(payload))) + mask + masked)

    def events(self, seconds):
        deadline = time.monotonic() + seconds
        message = None
        while True:
            remaining = deadline - time.monotonic()
            if remaining <= 0:
                raise TimeoutError
            self.conn.settimeout(remaining)
            header, length = self.read_exact(2)
            opcode = header & 0x0F
            eof = bool(header & 0x80)
            require(not header & 0x70 and not length & 0x80, "Invalid server WebSocket frame.")
            if length == 126:
                length = int.from_bytes(self.read_exact(2), "big")
            elif length == 127:
                length = int.from_bytes(self.read_exact(8), "big")
            require(length <= self.MAX_MESSAGE, "Server WebSocket frame exceeds the fixture limit.")
            if opcode in (8, 9, 10):
                require(eof and length <= 125, "Invalid server WebSocket control frame.")
            payload = self.read_exact(length)
            if opcode == 8:
                raise EOFError
            if opcode == 9:
                self.pong(payload)
                continue
            if opcode == 10:
                continue
            if opcode == 1:
                require(message is None, "Unexpected interleaved WebSocket message.")
                message = bytearray()
            require(opcode in (0, 1) and message is not None, "Unexpected server WebSocket data frame.")
            message.extend(payload)
            require(len(message) <= self.MAX_MESSAGE, "Server WebSocket message exceeds the fixture limit.")
            if eof:
                event = json.loads(message)
                require(isinstance(event, dict), "Unexpected WebSocket JSON type.")
                message = None
                yield event

    def expect(self, name, seconds):
        for event in self.events(seconds):
            if event.get("type") == "session" and event.get("event") == name:
                return event

    def peer_closed(self, seconds):
        try:
            for _ in self.events(seconds):
                pass
        except (EOFError, ConnectionError):
            return
        except TimeoutError:
            raise CheckFailed("Previous WebSocket stayed open after server exit.") from None


@contextmanager
def chat_socket(client, base, session_id):
    address = urlsplit(base)
    require(address.scheme == "http" and address.hostname == "127.0.0.1" and address.port,
            "Solo WebSocket must use the disposable Grasp loopback address.")
    path = "/api/solo/sessions/" + quote(session_id, safe="") + "/chat"
    request = Request(base + path)
    handler, = [item for item in client.handlers if isinstance(item, HTTPCookieProcessor)]
    handler.cookiejar.add_cookie_header(request)
    cookie = request.get_header("Cookie")
    require(cookie, "No authenticated session cookie is available for Solo WebSocket.")
    key = base64.b64encode(secrets.token_bytes(16)).decode("ascii")
    headers = (f"GET {path} HTTP/1.1\r\nHost: {address.netloc}\r\nOrigin: {base}\r\n"
               "Upgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Version: 13\r\n"
               f"Sec-WebSocket-Key: {key}\r\nCookie: {cookie}\r\n\r\n")
    with socket.create_connection((address.hostname, address.port), timeout=20) as conn:
        conn.sendall(headers.encode("ascii"))
        with conn.makefile("rb") as stream:
            status = stream.readline(8192).split()
            require(len(status) >= 2 and status[1] == b"101", "Solo WebSocket did not upgrade.")
            response = {}
            for _ in range(32):
                line = stream.readline(8192)
                if line == b"\r\n":
                    break
                field, separator, value = line.partition(b":")
                require(separator and line.endswith(b"\r\n"), "Invalid Solo WebSocket upgrade header.")
                response[field.lower()] = value.strip()
            else:
                raise CheckFailed("Too many Solo WebSocket upgrade headers.")
            accept = base64.b64encode(hashlib.sha1((key + ChatSocket.MAGIC).encode("ascii")).digest())
            connection = [part.strip() for part in response.get(b"connection", b"").lower().split(b",")]
            require(response.get(b"sec-websocket-accept") == accept and
                    response.get(b"upgrade", b"").lower() == b"websocket" and
                    b"upgrade" in connection,
                    "Solo WebSocket upgrade headers did not match.")
            yield ChatSocket(conn, stream)


def load_agent_e2e(checkout):
    finder = importlib.util.spec_from_file_location(
        "grasp_existing_agent_e2e", checkout / "sandbox-gateway/scripts/test-agent-switching.py")
    module = importlib.util.module_from_spec(finder)
    prior = sys.dont_write_bytecode
    try:
        sys.dont_write_bytecode = True
        finder.loader.exec_module(module)
    finally:
        sys.dont_write_bytecode = prior
    return module.E2E


def make_case(base_class, options, settings, private, solo):
    class SoloRestart(base_class):
        def launch(self, argv, env, name):
            if name != "server":
                return super().launch(argv, env, name)
            config_path = Path(argv[1])
            config = read_json(config_path)
            config["database"] = {"driver": "mysql", "dsn": (
                f'{settings["username"]}:{settings["password"]}@tcp(127.0.0.1:{settings["port"]})/'
                f'{settings["database"]}?parseTime=true')}
            config["security"] = {"secrets_key": base64.b64encode(secrets.token_bytes(32)).decode("ascii")}
            write_json(config_path, config)
            self.grasp_environment = env.copy()
            self.grasp_config = config_path
            return self.launch_grasp(argv[0], "main")

        def launch_grasp(self, binary, phase):
            self.grasp_process = super().launch(
                [str(binary), str(self.grasp_config)], self.grasp_environment, "server-" + phase)
            solo["control_plane"].append({"start": phase, "pid": self.grasp_process.pid,
                                          "time": datetime.now(timezone.utc).isoformat()})
            return self.grasp_process

        def release_ready(self, phase):
            self.launch_grasp(options.release_binary, phase)
            self.wait(lambda: self.request("/api/health").get("ready"), phase + " readiness")
            self.request("/api/auth/login", {"username": USER, "password": PASSWORD})
            solo["control_plane"][-1]["http_ready"] = True

        def stop_grasp(self, phase, old_chat):
            process = self.grasp_process
            require(process.poll() is None, "Grasp exited before the requested stop.")
            started = time.monotonic()
            os.killpg(process.pid, signal.SIGTERM)
            code = process.wait(timeout=options.stop_timeout)
            self.processes.remove(process)
            solo["control_plane"].append({"stop": phase, "pid": process.pid, "exit_code": code,
                                          "time": datetime.now(timezone.utc).isoformat(),
                                          "elapsed_s": round(time.monotonic() - started, 3)})
            require(code == 0, "Grasp did not exit cleanly on SIGTERM.")
            old_chat.peer_closed(10)
            solo["control_plane"][-1]["old_websocket_closed"] = True

    return SoloRestart(SimpleNamespace(server=options.main_binary, gateway=options.gateway,
                                       runtime_bundle=options.runtime_bundle, sandbox_image=options.sandbox_image,
                                       tools="opencode", output=private, keep_data=False))


def guest(case):
    sandboxes = case.request("/api/v1/sandboxes", base=case.gateway,
                             headers={"Authorization": "Bearer " + case.gateway_key})["sandboxes"]
    require(len(sandboxes) == 1, "The dedicated Gateway must contain exactly one Solo guest.")
    row = sandboxes[0]
    require(row.get("status") == "running" and isinstance(row.get("name"), str) and
            NAME.fullmatch(row["name"]) and isinstance(row.get("id"), str) and NAME.fullmatch(row["id"]),
            "The dedicated Gateway did not identify a running Solo guest.")
    identifier, running = command("docker", "inspect", "--type", "container", "--format",
                                  "{{.Id}} {{.State.Running}}", row["name"]).split()
    require(DIGEST.fullmatch(identifier) and running == "true", "The native Docker guest is not running.")
    return {"gateway_id": row["id"], "container_id": identifier}


def transcript(case, path, session_id, sandbox_id):
    state = case.request(path)
    require(state.get("id") == session_id and state.get("sandboxId") == sandbox_id and
            state.get("status") == "running", "Solo session or its resident identity changed.")
    row = case.request("/api/sandboxes/" + str(sandbox_id))
    require(row.get("id") == sandbox_id and row.get("threadId") == session_id,
            "Grasp did not associate the existing Sandbox with this Solo session.")
    rows = []
    for message in case.request(path + "/messages"):
        message_id, role = message.get("id"), message.get("role")
        require(isinstance(message_id, str) and role in ("user", "assistant", "system"),
                "Unexpected Solo transcript message identity.")
        if role == "assistant":
            turn_id = message.get("turnId")
            require(isinstance(turn_id, str) and NAME.fullmatch(turn_id) and
                    message_id == "reply:" + turn_id,
                    "The assistant message ID does not match its persisted turn.")
        else:
            require(NAME.fullmatch(message_id), "Unexpected Solo transcript message identity.")
        encoded = json.dumps(message.get("content"), sort_keys=True).encode("utf-8")
        rows.append({"id": message["id"], "role": message["role"],
                     "content_sha256": hashlib.sha256(encoded).hexdigest()})
    require(rows, "The persisted Solo transcript is empty.")
    return rows


def check_reply(state, reply, expected, tool, configuration_id):
    execution = reply.get("execution") or {}
    require(expected in reply.get("content", "") and execution.get("backend") == "opencode" and
            execution.get("configurationId") == configuration_id and execution.get("modelId") == tool["model"] and
            not state.get("busy"), "The persisted native OpenCode reply did not match the fixture.")


def check_model(case, scenario_id):
    requests = case.request("/__mock/report", base=case.model)["requests"]
    proof = {}
    for turn in ("seed", "reconnect"):
        rows = [row for row in requests if row.get("run") == scenario_id and row.get("turn") == turn]
        require(rows and not any(row.get("failure") for row in rows),
                "The model fixture reported a tool or scenario failure.")
        issued = {row["emittedTool"]["id"] for row in rows if row.get("emittedTool")}
        for row in rows:
            if not row.get("completed") or not any(
                    item.get("source") == "action_result" and item.get("passed")
                    for item in row.get("assertions", [])):
                continue
            matches = [item for item in row.get("toolResults", [])
                       if item.get("id") in issued and not item.get("isError")
                       and DIGEST.fullmatch(item.get("sha256", ""))]
            if matches:
                proof[turn] = {"native_tool_result_sha256": matches[0]["sha256"], "assertion": "passed"}
                break
        require(turn in proof, "The native OpenCode tool result was not observed by the model.")
    return proof


def run_solo(case, options, solo):
    solo["phase"] = "main_start"
    case.start()
    solo["control_plane"][-1]["http_ready"] = True
    tool, = case.tools
    require(tool.get("id") == "opencode" and tool.get("mode") == "native-cli",
            "The existing Agent E2E does not provide native OpenCode.")
    case.seed()
    scenario = "release-solo-" + secrets.token_hex(12)
    marker = "solo-file-" + secrets.token_hex(16)
    filename = shlex.quote("." + scenario + ".txt")
    seed_command = "printf '%s\\n' " + shlex.quote(marker) + " > " + filename + " && cat " + filename
    cases = [
        {"id": "seed", "reply": "SOLO_RELEASE_SEED_DONE",
         "actions": [{"kind": "shell", "command": seed_command, "expect": [marker]}]},
        {"id": "reconnect", "reply": "SOLO_RELEASE_RECONNECT_DONE",
         "actions": [{"kind": "shell", "command": "cat " + filename, "expect": [marker]}]},
    ]
    case.request("/__mock/scenarios", {"id": scenario, "turns": cases}, base=case.model)
    model_id = case.groups["opencode"]
    solo["phase"] = "main_http_seed"
    session = case.request("/api/solo/sessions",
                           {"agentName": "AgentMatrixE2E", "initialConfigurationId": model_id,
                            "initialModelId": tool["model"], "title": "Disposable release acceptance",
                            "text": f"[GRASP_MOCK run={scenario} turn=seed] Write the fixture file."})
    session_id = session["id"]
    require(isinstance(session_id, str) and NAME.fullmatch(session_id), "Invalid Solo session identifier.")
    case.sessions.append(session_id)
    path = "/api/solo/sessions/" + quote(session_id, safe="")
    state, reply = case.wait(lambda: case.completed(session_id, 1), "main native Solo seed", options.start_timeout)
    check_reply(state, reply, cases[0]["reply"], tool, model_id)
    sandbox_id = state.get("sandboxId")
    require(type(sandbox_id) is int and sandbox_id > 0, "Main Solo turn did not persist a Sandbox ID.")
    case.request(path + "/keep-alive", {"keepAlive": True}, method="PUT")
    original = transcript(case, path, session_id, sandbox_id)
    original_guest = guest(case)
    solo.update(session_id=session_id, sandbox_id=sandbox_id, guest=original_guest,
                main_transcript=original, backend="opencode")
    solo["phase"] = "main_to_release"
    with chat_socket(case.client, case.base, session_id) as main_chat:
        main_chat.expect("queue_state", 20)
        case.stop_grasp("main", main_chat)
    require(guest(case) == original_guest, "The original guest changed while main was offline.")
    case.release_ready("release_after_upgrade")
    require(transcript(case, path, session_id, sandbox_id) == original and guest(case) == original_guest,
            "The existing transcript or guest changed on upgrade.")
    solo["old_transcript_after_upgrade"] = "equal"
    solo["phase"] = "release_restart"
    with chat_socket(case.client, case.base, session_id) as release_chat:
        release_chat.expect("queue_state", 20)
        case.stop_grasp("release_after_upgrade", release_chat)
    require(guest(case) == original_guest, "The original guest changed while release was offline.")
    case.release_ready("release_after_restart")
    require(transcript(case, path, session_id, sandbox_id) == original and guest(case) == original_guest,
            "The existing transcript or guest changed on release restart.")
    solo["old_transcript_after_restart"] = "equal"
    solo["phase"] = "native_solo_reconnect"
    with chat_socket(case.client, case.base, session_id) as chat:
        chat.expect("queue_state", 20)
        case.request(path + "/turns", {"text": f"[GRASP_MOCK run={scenario} turn=reconnect] Read the fixture file."})
        chat.expect("turn_begin", options.turn_timeout)
        chat.expect("turn_done", options.turn_timeout)
    state, reply = case.wait(lambda: case.completed(session_id, 2), "reconnected native Solo reply",
                             options.turn_timeout)
    check_reply(state, reply, cases[1]["reply"], tool, model_id)
    after = transcript(case, path, session_id, sandbox_id)
    additions = after[len(original):]
    require(after[:len(original)] == original and any(row["role"] == "user" for row in additions)
            and any(row["role"] == "assistant" and row["id"] == reply["id"] for row in additions)
            and guest(case) == original_guest, "The guest or transcript changed across the reconnect turn.")
    solo["reconnected_transcript"] = after
    solo["new_websocket_events"] = ["queue_state", "turn_begin", "turn_done"]
    solo["model_tool_evidence"] = check_model(case, scenario)


def diagnostic(error):
    if isinstance(error, CheckFailed):
        return {"type": type(error).__name__, "message": str(error)}
    if isinstance(error, HTTPError):
        return {"type": type(error).__name__, "http_status": error.code}
    if isinstance(error, subprocess.CalledProcessError):
        return {"type": type(error).__name__, "exit_code": error.returncode}
    return {"type": type(error).__name__}


def run(options):
    solo = {"status": "failed", "phase": "preflight", "control_plane": []}
    result = {"requested": {"main": options.main_sha, "release": options.release_sha},
              "standard_mysql_run": {"status": "not_supplied", "known_issue": ISSUE},
              "supplemental_mysql_solo": solo}
    options.output.mkdir(parents=True, exist_ok=True)
    try:
        result["standard_mysql_run"] = observation(options.standard_run_evidence, options.main_sha, options.release_sha)
    except Exception as error:
        result["standard_mysql_run"] = {"status": "invalid_artifact", "known_issue": ISSUE,
                                        "failure": diagnostic(error)}
    with tempfile.TemporaryDirectory(prefix="grasp-solo-reconnect-") as private:
        case = None
        try:
            sources = {}
            for role, location, revision, binary in (
                    ("main", options.main_checkout, options.main_sha, options.main_binary),
                    ("release", options.release_checkout, options.release_sha, options.release_binary)):
                sources[role] = {"tree": verify_source(location, revision),
                                 "binary_sha256": verify_binary(binary, revision)}
            result["sources"] = sources
            image_id = command("docker", "image", "inspect", "--format", "{{.Id}}", options.sandbox_image)
            require(re.fullmatch(r"sha256:[0-9a-f]{64}", image_id), "Invalid native sandbox image identity.")
            result["shared_artifacts"] = {
                "gateway_sha256": digest(options.gateway),
                "runtime_bundle_sha256": digest(options.runtime_bundle),
                "sandbox_image_id": image_id,
            }
            settings = mysql_fixture(options.mysql_config)
            state = mysql_state(settings, empty=True)
            solo["mysql"] = state
            case = make_case(load_agent_e2e(options.main_checkout), options, settings, Path(private), solo)
            run_solo(case, options, solo)
            solo["phase"] = "verify_same_sources_and_database"
            require(mysql_state(settings) == state, "MySQL instance, database or strict mode changed.")
            verify_source(options.main_checkout, options.main_sha)
            verify_source(options.release_checkout, options.release_sha)
            solo.update(phase="complete", status="passed")
        except Exception as error:
            solo["failure"] = diagnostic(error)
        finally:
            if case is not None:
                try:
                    case.close()
                except Exception as error:
                    solo["cleanup_failure"] = diagnostic(error)
                    solo["status"] = "failed"
    report = options.output / "summary.json"
    write_json(report, result)
    (options.output / "SHA256SUMS").write_text(digest(report) + "  summary.json\n", encoding="ascii")
    print(f"MySQL Solo supplement: {solo['status']} ({solo['phase']}). Evidence: {report}")
    return 0 if solo["status"] == "passed" else 1


def positive(value):
    number = int(value)
    if number <= 0:
        raise argparse.ArgumentTypeError("expected a positive number of seconds")
    return number


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    execute = commands.add_parser("run", help="exercise real Grasp, gateway, MySQL and the native Docker guest")
    standard = commands.add_parser("report-standard", help="classify an existing restart/MySQL artifact offline")
    for mode in (execute, standard):
        mode.add_argument("--main-sha", required=True)
        mode.add_argument("--release-sha", required=True)
        mode.add_argument("--standard-run-evidence", type=Path, required=mode is standard)
    for name in ("main-checkout", "release-checkout", "main-binary", "release-binary", "gateway",
                 "runtime-bundle", "mysql-config", "output"):
        execute.add_argument("--" + name, required=True, type=lambda value: Path(value).resolve())
    execute.add_argument("--sandbox-image", required=True)
    execute.add_argument("--start-timeout", type=positive, default=900)
    execute.add_argument("--turn-timeout", type=positive, default=120)
    execute.add_argument("--stop-timeout", type=positive, default=30)
    arguments = parser.parse_args()
    if arguments.command == "report-standard":
        try:
            outcome = observation(arguments.standard_run_evidence, arguments.main_sha, arguments.release_sha)
        except Exception as error:
            print(json.dumps({"status": "invalid_artifact", "failure": diagnostic(error)}))
            return 1
        print(json.dumps(outcome, indent=2, sort_keys=True))
        return 0
    return run(arguments)


if __name__ == "__main__":
    raise SystemExit(main())
