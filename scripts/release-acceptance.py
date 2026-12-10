#!/usr/bin/env python3
"""Exercise an upgrade using real versions and disposable databases."""

import argparse
import base64
from contextlib import closing, contextmanager
from dataclasses import dataclass
from http.cookiejar import CookieJar
import json
import math
import os
from pathlib import Path
import platform
import secrets
import shutil
import socket
import sqlite3
import statistics
import subprocess
import tempfile
import time
from urllib.error import HTTPError, URLError
from urllib.parse import parse_qs, urlsplit
from urllib.request import HTTPCookieProcessor, ProxyHandler, Request, build_opener


ROOT = Path(__file__).resolve().parents[1]
HELPERS = Path(__file__).with_name("release-acceptance")
DRIVERS = ("sqlite", "mysql", "postgres")
USERNAME = "release-check"
PASSWORD = "synthetic-release-acceptance-password"
CREDENTIAL_VALUE = "synthetic-release-acceptance-credential"
CREDENTIAL_NAME = "Release acceptance fixture"
WORKFLOW_ID = "wf-release-acceptance"
HISTORY_RUN = "run-release-acceptance"
SAFE_ENV = {key: os.environ[key] for key in ("PATH", "LANG", "LC_ALL", "TZ") if key in os.environ}
FIXTURE_ID = secrets.token_hex(6)
RESPONSE_CLOCKS = {
    "run": ("durationSec", "status", "waiting_human", 1),
    "share_status": ("remainingSec", "state", "active", -1),
    "public_share": ("remainingSec", "status", "active", -1),
}


def write_json(path, data):
    path.write_text(json.dumps(data, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")


def command(args, **kwargs):
    return subprocess.run(args, check=True, **kwargs)


def revision(repo, ref):
    return command(
        ["git", "rev-parse", "--verify", "--end-of-options", f"{ref}^{{commit}}"],
        cwd=repo, capture_output=True, text=True,
    ).stdout.strip()


def archive_server(repo, rev, to):
    to.mkdir()
    components = command(["git", "ls-tree", "--name-only", rev, "--", "server", "plugins"],
                         cwd=repo, capture_output=True, text=True).stdout.splitlines()
    with subprocess.Popen(["git", "archive", rev, *components], cwd=repo, stdout=subprocess.PIPE) as archive:
        command(["tar", "-x", "-C", to], stdin=archive.stdout)
        if archive.wait():
            raise RuntimeError(f"git archive failed for {rev}")
    return to / "server"


def build_versions(repo, refs, to, evidence):
    binaries = {}
    for name, rev in refs.items():
        source = archive_server(repo, rev, to / name)
        binary = to / f"grasp-{name}"
        with (evidence / f"build-{name}.log").open("w") as output:
            command(["go", "build", "-buildvcs=false", "-o", binary, "./cmd/server"],
                    cwd=source, stdout=output, stderr=subprocess.STDOUT)
        binaries[name] = binary
        if name == "main":
            overlay = to / "overlay.json"
            injection = source / "cmd" / "release-acceptance-fixture" / "main.go"
            write_json(overlay, {"Replace": {str(injection): str(HELPERS / "main.go")}})
            with (evidence / "build-fixtures.log").open("w") as output:
                command(["go", "build", "-buildvcs=false", f"-overlay={overlay}", "-o",
                         to / "fixtures", "./cmd/release-acceptance-fixture"], cwd=source,
                        stdout=output, stderr=subprocess.STDOUT)
    return binaries, to / "fixtures"


def call_helper(binary, operation, **fields):
    proc = subprocess.run([binary], input=json.dumps({"Operation": operation, **fields}),
                          text=True, capture_output=True, env=SAFE_ENV)
    if proc.returncode:
        raise RuntimeError(f"database fixture {operation} failed: {proc.stderr.strip()}")
    return json.loads(proc.stdout)


@dataclass
class Database:
    name: str
    path: Path
    dsn: str = ""


class Fixtures:
    def __init__(self, driver, helper, work):
        self.driver = driver
        self.helper = helper
        self.work = work
        self.admin_dsn = os.environ.get(f"GRASP_ACCEPTANCE_{driver.upper()}_ADMIN_DSN", "")
        self.created = []

    def admin(self, operation, **fields):
        return call_helper(self.helper, operation, Driver=self.driver, AdminDSN=self.admin_dsn, **fields)

    def info(self):
        if self.driver == "sqlite":
            return {"backup_library": sqlite3.sqlite_version}
        if not self.admin_dsn:
            raise RuntimeError(f"set GRASP_ACCEPTANCE_{self.driver.upper()}_ADMIN_DSN")
        return self.admin("info")

    def allocate(self, role, source=None):
        path = self.work / role
        name = f"grasp_accept_{FIXTURE_ID}_{role}"
        if source is None:
            path.mkdir()
        else:
            shutil.copytree(source.path, path, ignore=shutil.ignore_patterns("grasp.db*"))
        if self.driver == "sqlite":
            if source is not None:
                with (closing(sqlite3.connect(source.path / "grasp.db")) as original,
                      closing(sqlite3.connect(path / "grasp.db")) as copy):
                    original.backup(copy)
            return Database(name, path)
        if source is None:
            allocated = self.admin("create", Name=name)
        else:
            allocated = self.admin("clone", Name=name, Source=source.name)
        self.created.append(name)
        return Database(name, path, allocated["dsn"])

    def close(self):
        errors = []
        for name in reversed(self.created):
            try:
                self.admin("drop", Name=name)
            except RuntimeError as err:
                errors.append(f"{name}: {err}")
        if errors:
            raise RuntimeError("database cleanup failed: " + "\n".join(errors))


@dataclass
class Response:
    status: int
    headers: dict
    body: bytes

    def json(self):
        return json.loads(self.body)

    def evidence(self, name):
        if "json" in self.headers.get("content-type", ""):
            content = self.json()
            if name == "public_share":
                # The public viewer emits a fresh CSP nonce on every request.
                content.pop("nonce", None)
        else:
            content = {"base64": base64.b64encode(self.body).decode("ascii")}
        return {"status": self.status, "headers": self.headers, "body": content}


class HTTP:
    def __init__(self, url):
        self.url = url
        self.opener = build_opener(ProxyHandler({}), HTTPCookieProcessor(CookieJar()))

    def request(self, path, method="GET", payload=None, *, headers=None, timeout=10):
        data = json.dumps(payload).encode() if payload is not None else None
        req = Request(self.url + path, data, method=method, headers=headers or {})
        if data is not None:
            req.add_header("Content-Type", "application/json")
        try:
            response = self.opener.open(req, timeout=timeout)
        except HTTPError as err:
            response = err
        with response:
            selected = {key: response.headers[key] for key in ("content-type", "content-disposition", "etag")
                        if key in response.headers}
            return Response(response.status, selected, response.read())

    def login(self):
        return require_ok(self.request("/api/auth/login", "POST", {"username": USERNAME, "password": PASSWORD}),
                          "login")


def require_status(response, status, label):
    if response.status != status:
        raise RuntimeError(f"{label}: HTTP {response.status}: {response.body[:700].decode(errors='replace')}")
    return response


def require_ok(response, label):
    return require_status(response, 200, label)


def local_port():
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        return sock.getsockname()[1]


@dataclass
class Running:
    api: HTTP
    process: subprocess.Popen
    config: Path
    startup_ms: float
    logfile: Path


@dataclass
class MainFixture:
    ids: dict
    records: dict
    observed_at: float
    run_creation: dict
    historical_fallback: bool
    browser: dict | None


@contextmanager
def launch(binary, database, driver, key, label, work, evidence, timeout, web_dist=None):
    run_dir = work / label
    run_dir.mkdir()
    if web_dist:
        (run_dir / "web").mkdir()
        (run_dir / "web" / "dist").symlink_to(web_dist, target_is_directory=True)
    config = run_dir / "config.json"
    port = local_port()
    url = f"http://127.0.0.1:{port}"
    data = database.path
    write_json(config, {
        "server": {"port": port, "deployment_mode": "local-demo", "public_advertise": url},
        "database": {"driver": driver, "path": str(data / "grasp.db"), "dsn": database.dsn},
        "security": {"secrets_key": key},
        "sandbox": {"gateway_url": "http://127.0.0.1:1", "opencode_catalog_url": "http://127.0.0.1:1",
                    "work_dir": str(data / "sandbox")},
        "ssh_gateway": {"enabled": False},
        "storage": {"blobs_root": str(data / "blobs")},
        "engine": {"profiles_root": str(data / "profiles")},
        "solo_backup": {"local_dir": str(data / "backup")},
    })
    config.chmod(0o600)
    logfile = evidence / f"{label}.log"
    app = HTTP(url)
    with logfile.open("w") as output:
        start = time.monotonic()
        proc = subprocess.Popen([binary, config], cwd=run_dir, env=SAFE_ENV,
                                stdout=output, stderr=subprocess.STDOUT)
        try:
            last_status = "unreachable"
            while time.monotonic() - start < timeout:
                if proc.poll() is not None:
                    raise RuntimeError(f"{label} exited with {proc.returncode}; see {logfile}")
                try:
                    response = app.request("/api/health", timeout=1)
                    last_status = response.status
                    if response.status == 200 and response.json().get("ready") is True:
                        break
                except (URLError, TimeoutError):
                    pass
                time.sleep(0.025)
            else:
                raise RuntimeError(f"{label} did not reach ready, last probe {last_status}; see {logfile}")
            yield Running(app, proc, config, (time.monotonic() - start) * 1000, logfile)
        finally:
            if proc.poll() is None:
                proc.terminate()
                try:
                    proc.wait(timeout=30)
                except subprocess.TimeoutExpired:
                    proc.kill()
                    proc.wait()
                    raise RuntimeError(f"{label} failed to stop within 30 seconds; see {logfile}")


def initialize_identity(binary, running):
    code = command([binary, "setup-code", running.config], cwd=running.config.parent, env=SAFE_ENV,
                   capture_output=True, text=True).stdout.strip()
    require_status(running.api.request("/api/auth/setup", "POST", {
        "username": USERNAME, "password": PASSWORD, "setup_code": code,
    }), 201, "auth setup")


def create_workflow(api, workflow_id, gate=False):
    nodes = [{"id": "input", "type": "input", "label": "Input"}]
    if gate:
        nodes.append({"id": "review", "type": "human_gate", "label": "Review",
                      "config": {"title": "Inspect the persisted artifact",
                                 "actions": [{"id": "approve", "label": "Approve"}]}})
    nodes.append({"id": "output", "type": "output", "label": "Output"})
    edges = [{"id": f"edge-{number}", "source": a["id"], "target": b["id"]}
             for number, (a, b) in enumerate(zip(nodes, nodes[1:]))]
    require_ok(api.request("/api/workflows", "POST", {"id": workflow_id,
               "name": f"Release acceptance {workflow_id}", "nodes": nodes, "edges": edges}), "save workflow")


def probe_run(running, driver):
    app = running.api
    response = app.request("/api/workflows/wf-release-probe/runs", "POST", {})
    evidence = response.evidence("run_creation")
    if response.status == 200:
        if not response.json().get("id"):
            raise RuntimeError("Run creation returned no id")
        if driver == "mysql":
            evidence["known_issue"] = "#1589 did not reproduce"
        return evidence
    if driver == "mysql":
        log_tail = running.logfile.read_text(encoding="utf-8", errors="replace").splitlines()
        matches = [line for line in log_tail if "1292" in line and "started_at" in line and "0000-00-00" in line]
        if matches:
            evidence["known_issue"] = "#1589"
            evidence["server_errors"] = matches
            return evidence
    require_ok(response, "create Run probe")


def wait_run(api, run_id, status):
    until = time.monotonic() + 15
    while time.monotonic() < until:
        row = require_ok(api.request(f"/api/runs/{run_id}"), "read newly created Run").json()
        if row.get("run", row).get("status") == status:
            return
        time.sleep(0.05)
    raise RuntimeError(f"newly created Run did not reach {status}")


def start_fixture(helper, binaries, fixtures, database, key, work, evidence, options):
    main = binaries["main"]
    with launch(main, database, fixtures.driver, key, "main-seed", work, evidence, options.startup_timeout) as running:
        initialize_identity(main, running)
        api = running.api
        create_workflow(api, "wf-release-probe")
        create_workflow(api, WORKFLOW_ID, gate=True)
        require_ok(api.request("/api/workspace/credentials", "POST", {
            "purpose": "model_api", "issuer": "custom", "name": CREDENTIAL_NAME,
            "secretKind": "api_key", "value": CREDENTIAL_VALUE,
        }), "seed workspace credential")
        run_creation = probe_run(running, fixtures.driver)
        write_json(evidence / "main-run-creation.json", run_creation)
        historical_run = HISTORY_RUN
        fallback = run_creation.get("known_issue") == "#1589"
        if not fallback:
            wait_run(api, run_creation["body"]["id"], "completed")
            historical_run = require_ok(api.request(f"/api/workflows/{WORKFLOW_ID}/runs", "POST", {}),
                                        "create gated Run").json()["id"]
            wait_run(api, historical_run, "waiting_human")
    ids = call_helper(helper, "seed", Driver=fixtures.driver, DSN=database.dsn,
                      Path=str(database.path / "grasp.db"), Blobs=str(database.path / "blobs"),
                      Workflow=WORKFLOW_ID, Run=historical_run, Username=USERNAME, RunFallback=fallback)
    with launch(main, database, fixtures.driver, key, "main-reference", work, evidence, options.startup_timeout,
                options.main_web_dist) as running:
        api = running.api
        api.login()
        share = require_ok(api.request(share_path(ids), "POST", {"ttlTier": "24h", "permissionPreset": "full"}),
                           "create share link").json()
        ids["share_token"] = parse_qs(urlsplit(share["url"]).fragment)["t"][0]
        ids["share_visitor"] = secrets.token_hex(16)
        baseline = check_records(api, ids)
        captured_at = time.monotonic()
        write_json(evidence / "main-http.json", baseline)
        browser = browser_check("main", api.url, ids, options, work, evidence)
    return MainFixture(ids, baseline, captured_at, run_creation, fallback, browser)


def share_path(ids):
    return f"/api/runs/{ids['run']}/nodes/{ids['gate']}/share-link"


def probes(ids):
    return {
        "run": (f"/api/runs/{ids['run']}", {}),
        "solo": (f"/api/solo/sessions/{ids['solo']}", {}),
        "solo_messages": (f"/api/solo/sessions/{ids['solo']}/messages", {}),
        "artifact_list": (f"/api/runs/{ids['run']}/artifacts", {}),
        "artifact_bytes": (f"/api/artifacts/{ids['artifact']}/download", {}),
        "credentials": ("/api/workspace/credentials", {}),
        "share_status": (share_path(ids), {}),
        "public_share": ("/public/approvals/preview", {"X-Gate-Share-Token": ids["share_token"],
                                                     "X-Gate-Share-Visitor": ids["share_visitor"]}),
    }


def check_records(api, ids):
    seen = {name: require_ok(api.request(path, headers=headers), name).evidence(name)
            for name, (path, headers) in probes(ids).items()}
    must_contain = {
        "run": ids["run"],
        "solo": ids["solo"],
        "solo_messages": ids["solo_message"],
        "artifact_list": ids["artifact_name"],
        "credentials": CREDENTIAL_NAME,
    }
    for key, fragment in must_contain.items():
        if fragment not in json.dumps(seen[key]["body"], ensure_ascii=False):
            raise RuntimeError(f"fixture content missing from {key}")
    if seen["artifact_bytes"]["body"] != {"base64": base64.b64encode(ids["artifact_content"].encode()).decode()}:
        raise RuntimeError("wrong historical artifact bytes")
    if CREDENTIAL_VALUE in json.dumps(seen["credentials"]):
        raise RuntimeError("credential value appeared in its list response")
    if seen["share_status"]["body"]["state"] != "active" or seen["public_share"]["body"]["status"] != "active":
        raise RuntimeError("persisted share is not active")
    return seen


def compare_records(before, after, elapsed):
    differences = []
    for name, first in before.items():
        second = after[name]
        if name in RESPONSE_CLOCKS:
            field, status, expected, direction = RESPONSE_CLOCKS[name]
            original, reopened = first["body"], second["body"]
            old, new = original.get(field), reopened.get(field)
            # Preserve raw samples. Check elapsed/remaining whole-second
            # clocks with rounding and compare every other field exactly.
            if (original.get(status) == reopened.get(status) == expected and
                    type(old) is type(new) is int and min(old, new) >= 0):
                advance = direction * (new - old)
                if advance < 0 or abs(advance - elapsed) > 2:
                    differences.append(f"{name}.{field}")
                    continue
                first = {**first, "body": {k: v for k, v in original.items() if k != field}}
                second = {**second, "body": {k: v for k, v in reopened.items() if k != field}}
        if first != second:
            differences.append(name)
    return differences


def browser_check(version, base_url, ids, options, work, evidence):
    if not options.browser_web:
        return None
    settings = work / f"browser-{version}.json"
    write_json(settings, {"base": base_url, "fixture": ids, "username": USERNAME, "password": PASSWORD,
                          "web": str(options.browser_web)})
    settings.chmod(0o600)
    browser_variables = (
        "PLAYWRIGHT_BROWSERS_PATH", "PLAYWRIGHT_SKIP_VALIDATE_HOST_REQUIREMENTS",
        "DISPLAY", "XAUTHORITY", "LD_LIBRARY_PATH", "GSETTINGS_SCHEMA_DIR",
        "GST_PLUGIN_SYSTEM_PATH_1_0", "GST_REGISTRY",
    )
    environment = SAFE_ENV | {key: os.environ[key] for key in browser_variables if key in os.environ}
    logfile = f"browser-{version}.log"
    with (evidence / logfile).open("w") as output:
        try:
            result = subprocess.run(["node", HELPERS / "browser.mjs", settings], env=environment,
                                    stdout=output, stderr=subprocess.STDOUT)
        except OSError as err:
            print(err, file=output)
            return {"status": "failed", "log": logfile}
    return {"status": "pass" if result.returncode == 0 else "failed", "log": logfile}


def process_rss_kib(process):
    for line in Path(f"/proc/{process.pid}/status").read_text().splitlines():
        if line.startswith("VmRSS:"):
            return int(line.split()[1])
    raise RuntimeError("RSS unavailable for fixture process")


def timed_reads(running, ids, repetitions, warmups):
    running.api.login()
    routes = probes(ids)
    samples = {name: [] for name in routes}
    for iteration in range(warmups + repetitions):
        if iteration == warmups:
            rss = process_rss_kib(running.process)
        for name, (path, headers) in routes.items():
            start = time.perf_counter_ns()
            response = running.api.request(path, headers=headers)
            duration_ms = (time.perf_counter_ns() - start) / 1_000_000
            require_ok(response, name)
            if iteration >= warmups:
                samples[name].append(duration_ms)
    return {"startup_ms": running.startup_ms, "rss_kib": rss, "http_ms": samples}


def distribution(values):
    return {"count": len(values), "median": statistics.median(values),
            "p95": sorted(values)[math.ceil(0.95 * len(values)) - 1]}


def metrics_summary(raw):
    result = {}
    for version, samples in raw.items():
        result[version] = {
            "startup_ms": distribution([sample["startup_ms"] for sample in samples]),
            "rss_kib": distribution([sample["rss_kib"] for sample in samples]),
            "http_ms": {name: distribution([value for sample in samples for value in sample["http_ms"][name]])
                        for name in samples[0]["http_ms"]},
        }
    return result


def run_upgrade(repo, options, evidence, work):
    refs = {"main": revision(repo, options.main_ref), "release": revision(repo, options.release_ref)}
    write_json(evidence / "revisions.json", refs)
    write_json(evidence / "sampling.json", {
        "system": platform.system(), "machine": platform.machine(), "kernel": platform.release(),
        "cpus_available": len(os.sched_getaffinity(0)), "startup_rounds": options.startup_rounds,
        "requests_per_endpoint_per_round": options.requests, "warmups_per_endpoint_per_round": options.warmup,
        "startup_clock": "process spawn to first ready HTTP response",
        "rss": "Linux VmRSS in KiB after warming all endpoints",
        "http_clock": "client elapsed time through complete response bytes",
    })
    binaries, helper = build_versions(repo, refs, work, evidence)
    reports = {}
    for driver in options.driver or DRIVERS:
        print(f"{driver}: upgrading a database created by {refs['main'][:9]}", flush=True)
        result = {"status": "failed", "phases": {}}
        reports[driver] = result
        db_evidence = evidence / driver
        db_work = work / driver
        db_evidence.mkdir()
        db_work.mkdir()
        fixtures = Fixtures(driver, helper, db_work)
        try:
            result["database"] = fixtures.info()
            baseline_db = fixtures.allocate("original")
            key = base64.b64encode(secrets.token_bytes(32)).decode()
            reference = start_fixture(
                helper, binaries, fixtures, baseline_db, key, db_work, db_evidence, options,
            )
            ids = reference.ids
            main_creation = reference.run_creation
            browser_results = {}
            if reference.browser is not None:
                browser_results["main"] = reference.browser
                result["phases"]["browser"] = browser_results
            result["fixture"] = {
                "historical_run": ("main persistence fixture after #1589" if reference.historical_fallback
                                   else "main HTTP creation"),
                "solo_transcript": "main persistence fixture",
                "artifact": "main ArtifactService.SaveFile",
                "credential_and_share": "main HTTP creation",
            }
            # Every measurement opens a fresh copy of the pre-upgrade data.
            copies = [{version: fixtures.allocate(f"perf_{version}_{index}", baseline_db)
                       for version in refs} for index in range(options.startup_rounds)]
            with launch(binaries["release"], baseline_db, driver, key, "release-upgrade", db_work, db_evidence,
                        options.startup_timeout, options.release_web_dist) as running:
                running.api.login()
                upgraded = check_records(running.api, ids)
                elapsed = time.monotonic() - reference.observed_at
                write_json(db_evidence / "release-http.json", upgraded)
                differences = compare_records(reference.records, upgraded, elapsed)
                result["phases"]["upgrade"] = {
                    "same_database": True, "startup_ms": running.startup_ms,
                    "http_equal": not differences, "http_probes": list(reference.records),
                    "http_comparison_interval_s": elapsed,
                }
                if differences:
                    raise RuntimeError("upgraded HTTP response differs: " + ", ".join(differences))
                release_browser = browser_check("release", running.api.url, ids, options, db_work, db_evidence)
                if release_browser is not None:
                    browser_results["release"] = release_browser
                release_creation = probe_run(running, driver)
                write_json(db_evidence / "release-run-creation.json", release_creation)
                result["phases"]["run_creation"] = {
                    "main": main_creation.get("known_issue", main_creation["status"]),
                    "release": release_creation.get("known_issue", release_creation["status"]),
                }
                if driver == "mysql" and reference.historical_fallback and release_creation["status"] == 200:
                    wait_run(running.api, release_creation["body"]["id"], "completed")
                    result["phases"]["run_creation"]["release_terminal_status"] = "completed"
                elif (main_creation["status"] != release_creation["status"] or
                        main_creation.get("known_issue") != release_creation.get("known_issue")):
                    raise RuntimeError("the release changes the known Run creation behavior")
            raw = {version: [] for version in refs}
            for index, pair in enumerate(copies):
                order = ("main", "release") if index % 2 == 0 else ("release", "main")
                for version in order:
                    with launch(binaries[version], pair[version], driver, key, f"perf-{version}-{index}",
                                db_work, db_evidence, options.startup_timeout) as running:
                        raw[version].append(timed_reads(running, ids, options.requests, options.warmup))
                write_json(db_evidence / "samples.json", raw)
            result["phases"]["performance"] = metrics_summary(raw)
            failed_browsers = [name for name, browser in browser_results.items() if browser["status"] == "failed"]
            if failed_browsers:
                result["error"] = "real-browser probe failed for " + ", ".join(failed_browsers)
            else:
                result["status"] = "pass_with_known_issue" if release_creation.get("known_issue") == "#1589" else "pass"
        except (RuntimeError, OSError, subprocess.CalledProcessError, KeyError, ValueError) as err:
            result["error"] = str(err)
            print(f"{driver}: {err}", flush=True)
        finally:
            try:
                fixtures.close()
            except RuntimeError as err:
                result["status"] = "failed"
                result["cleanup_error"] = str(err)
            write_json(db_evidence / "summary.json", result)
            write_json(evidence / "summary.json", reports)
    print(evidence / "summary.json")
    return int(any(report["status"] == "failed" for report in reports.values()))


def positive(raw):
    value = int(raw)
    if value <= 0:
        raise argparse.ArgumentTypeError("needs a positive integer")
    return value


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--repo", type=Path, default=ROOT)
    parser.add_argument("--main-ref", required=True)
    parser.add_argument("--release-ref", required=True)
    parser.add_argument("--driver", choices=DRIVERS, action="append")
    parser.add_argument("--output", required=True, type=Path, help="new directory for reports")
    parser.add_argument("--startup-rounds", type=positive, default=5)
    parser.add_argument("--requests", type=positive, default=30, help="recorded requests per endpoint per round")
    parser.add_argument("--warmup", type=positive, default=3, help="unrecorded requests per endpoint per round")
    parser.add_argument("--startup-timeout", type=positive, default=60)
    parser.add_argument("--browser-web", type=Path, help="web directory with Playwright installed")
    parser.add_argument("--main-web-dist", type=Path)
    parser.add_argument("--release-web-dist", type=Path)
    options = parser.parse_args()
    browser_paths = (options.browser_web, options.main_web_dist, options.release_web_dist)
    if any(browser_paths) and not all(browser_paths):
        parser.error("browser verification needs --browser-web and both versions' --*-web-dist directories")
    for key in ("browser_web", "main_web_dist", "release_web_dist"):
        path = getattr(options, key)
        if path:
            setattr(options, key, path.resolve(strict=True))
    if options.driver and len(set(options.driver)) != len(options.driver):
        parser.error("select each driver at most once")
    evidence = options.output.resolve()
    evidence.mkdir(mode=0o700, parents=True)
    with tempfile.TemporaryDirectory(prefix="grasp-release-acceptance-") as directory:
        return run_upgrade(options.repo.resolve(), options, evidence, Path(directory))


if __name__ == "__main__":
    raise SystemExit(main())
