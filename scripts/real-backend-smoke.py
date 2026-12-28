#!/usr/bin/env python3
"""Exercise one built product against a standalone Gateway and a fresh PostgreSQL installation.

Products with Web run the real browser journey. Server-only builds use an HTTP
cookie jar to check installation, project idempotency and actual plugin routes.
"""

import argparse
from contextlib import ExitStack
import json
import os
from pathlib import Path
import secrets
import subprocess
import sys
import tempfile

from backend_probe import (SAFE_ENV, TestPostgres, check_page_harness, exercise_api, free_port,
                           gateway_fixture, wait_ready, write_config)
from startup_probe import (OLD_PATHS, check_build, check_guest, check_legacy, check_process,
                           exercise_doctor, observe_delivery, start_project)


HERE = Path(__file__).resolve().parent
BROWSER_ENV = ("PLAYWRIGHT_BROWSERS_PATH", "DISPLAY", "XAUTHORITY")


def check_nonempty_database(server, config, work, postgres):
    """Initialization must reject unrelated tables and leave their data intact."""
    postgres.sql("CREATE DATABASE occupied OWNER grasp", "postgres")
    settings = json.loads(config.read_text())
    settings["database"]["dsn"] = settings["database"]["dsn"].replace("/grasp?", "/occupied?")
    config = work / "occupied.json"
    config.write_text(json.dumps(settings))

    def sql(statement):
        return postgres.sql(statement, "occupied", user="grasp")

    sql("CREATE TABLE retained (id INTEGER PRIMARY KEY, message TEXT)")
    sql("INSERT INTO retained VALUES (1, 'keep this message')")
    attempt = subprocess.run([server, config], cwd=work, env=SAFE_ENV, timeout=25,
                             text=True, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
    if attempt.returncode == 0 or "an empty Grasp database is required" not in attempt.stdout:
        raise RuntimeError("expected the server to reject the nonempty database")
    if (sql("SELECT tablename FROM pg_tables WHERE schemaname = 'public'") != "retained"
            or sql("SELECT * FROM retained") != "1|keep this message"):
        raise RuntimeError("server changed unrelated data")


def stop(process):
    if process.poll() is None:
        process.terminate()
        try:
            process.wait(timeout=30)
        except subprocess.TimeoutExpired:
            process.kill()
            process.wait()


def run_smoke(args, work, output, product, plugins, browser):
    build = args.build.resolve()
    image, manifest = check_build(product, build, args.revision)
    postgres = TestPostgres()
    server = product / "grasp"
    key = secrets.token_hex(32)
    token = secrets.token_hex(32)
    env = dict(SAFE_ENV, GRASP_REDIS_URL=postgres.server_redis, GRASP_GATEWAY_SECRET=key, GRASP_DOCTOR_TOKEN=token)
    pool = gateway_fixture.gateway_environment(work, key, free_port(), env, control_port=free_port())
    pool.update(SBGW_DRIVER="docker", SBGW_DOCKER_IMAGE=image, **postgres.gateway)
    config, url = write_config(work, free_port(), database=postgres.server, gateway=pool,
                               runtime=build / "sandbox-runtime.tgz")
    check_legacy(server, config, build / "gateway", image, postgres, work)
    check_nonempty_database(server, config, work, postgres)
    for database in ("grasp", "grasp_gateway"):
        if postgres.sql("SELECT count(*) FROM pg_tables WHERE schemaname = 'public'", database) != "0":
            raise RuntimeError(f"expected empty database {database}")
    print("ok   empty PostgreSQL databases and S3 bucket", flush=True)
    with ExitStack() as stack:
        log = stack.enter_context((output / "server.log").open("w"))
        stack.callback(gateway_fixture.remove_test_guests, pool["SBGW_POOL_ID"])
        requests = stack.enter_context(observe_delivery(pool))

        def launch(command, settings):
            process = subprocess.Popen(command, cwd=work, env=settings, stdout=log, stderr=subprocess.STDOUT)
            stack.callback(stop, process)
            return process

        gateway = launch([build / "gateway"], SAFE_ENV | pool)
        gateway_fixture.wait_gateway(pool, gateway, args.timeout)
        check_process(gateway, [build / "gateway"])
        process = launch([server, config], env)
        health = wait_ready(url, process, args.timeout)
        check_process(process, [server, config])
        if health.get("commit") != args.revision[:7]:
            raise RuntimeError("running Server revision differs from build")
        print("ok   Server /api/health ready, both process commands verified", flush=True)
        check_page_harness(url, product, plugins)
        setup_code = subprocess.run([server, "setup-code", config], cwd=work, env=SAFE_ENV, check=True,
                                    capture_output=True, text=True).stdout.strip()
        if "web" in plugins:
            settings = work / "browser.json"
            settings.write_text(json.dumps({
                "base": url, "plugins": plugins, "setupCode": setup_code, "web": str(args.web.resolve()), "output": str(output),
                "username": "smoke-admin", "password": "real-backend-" + secrets.token_hex(8),
            }))
            settings.chmod(0o600)
            subprocess.run(["node", HERE / "real-backend-smoke.mjs", settings], env=SAFE_ENV | browser, check=True)
        else:
            call, project = exercise_api(url, setup_code, plugins)
        exercise_doctor(url, token, pool, build, manifest, requests)
        if "web" not in plugins:
            start_project(call, project)
            check_guest(pool, build, manifest, requests)
    logs = (output / "server.log").read_text()
    if any(path in logs for path in OLD_PATHS):
        raise RuntimeError("legacy connection found in Server or Gateway logs")
    print("ok   no old paths in bootstrap requests or guest, Server and Gateway logs")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--build", required=True, type=Path, help="Gateway, runtime and immutable sandbox image ID")
    parser.add_argument("--revision", required=True, help="source revision stamped by build-profile.py")
    parser.add_argument("--product", required=True, type=Path, help="Output from build-profile.py")
    parser.add_argument("--web", type=Path, help="Web workspace with Playwright for browser products")
    parser.add_argument("--output", type=Path, help="directory for the server log and screenshots")
    parser.add_argument("--timeout", type=int, default=60)
    args = parser.parse_args()

    browser = {key: os.environ[key] for key in BROWSER_ENV if key in os.environ}
    cache = Path(os.environ.get("XDG_CACHE_HOME", Path.home() / ".cache"))
    browser.setdefault("PLAYWRIGHT_BROWSERS_PATH", str(cache / "ms-playwright"))
    with tempfile.TemporaryDirectory(prefix="grasp-real-backend-") as raw:
        work = Path(raw)
        SAFE_ENV["HOME"] = str(work)
        os.environ.clear()
        os.environ.update(SAFE_ENV)
        output = (args.output or work / "output").resolve()
        output.mkdir(parents=True, exist_ok=True)
        product = args.product.resolve()
        plugins = json.loads((product / "profile.json").read_text())["Plugins"]
        if "web" in plugins:
            if not args.web:
                parser.error("--web is required for a browser product")
            (work / "web").mkdir()
            (work / "web" / "dist").symlink_to(product / "web/dist", target_is_directory=True)
        try:
            run_smoke(args, work, output, product, plugins, browser)
        except (RuntimeError, subprocess.CalledProcessError) as error:
            print(f"real-backend-smoke: {error}; see {output / 'server.log'}", file=sys.stderr)
            return 1
        return 0


if __name__ == "__main__":
    sys.exit(main())
