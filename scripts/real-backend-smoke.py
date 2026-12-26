#!/usr/bin/env python3
"""Exercise one built product against a standalone Gateway and a fresh PostgreSQL installation.

Products with Web run the real browser journey. Server-only builds use an HTTP
cookie jar to check installation, project idempotency and actual plugin routes.
"""

import argparse
import json
import os
from pathlib import Path
import secrets
import subprocess
import sys
import tempfile

from backend_probe import SAFE_ENV, TestPostgres, check_page_harness, exercise_api, free_port, wait_ready, write_config


HERE = Path(__file__).resolve().parent
BROWSER_ENV = ("PLAYWRIGHT_BROWSERS_PATH", "DISPLAY", "XAUTHORITY")


def check_nonempty_database(server, config, work, postgres):
    """Initialization must reject unrelated tables and leave their data intact."""
    postgres.sql("CREATE TABLE retained (id INTEGER PRIMARY KEY, message TEXT)")
    postgres.sql("INSERT INTO retained VALUES (1, 'keep this message')")
    attempt = subprocess.run([server, config], cwd=work, env=SAFE_ENV, timeout=25,
                             text=True, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
    if attempt.returncode == 0 or "an empty Grasp database is required" not in attempt.stdout:
        raise RuntimeError("expected the server to reject the nonempty database")
    if (postgres.sql("SELECT tablename FROM pg_tables WHERE schemaname = 'public'") != "retained"
            or postgres.sql("SELECT * FROM retained") != "1|keep this message"):
        raise RuntimeError("server changed unrelated data")
    postgres.sql("DROP TABLE retained")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--gateway", required=True, type=Path, help="built Gateway binary")
    parser.add_argument("--product", required=True, type=Path, help="Output from build-profile.py")
    parser.add_argument("--web", type=Path, help="Web workspace with Playwright for browser products")
    parser.add_argument("--output", type=Path, help="directory for the server log and screenshots")
    parser.add_argument("--timeout", type=int, default=60)
    args = parser.parse_args()

    with tempfile.TemporaryDirectory(prefix="grasp-real-backend-") as raw:
        work = Path(raw)
        output = (args.output or work / "output").resolve()
        output.mkdir(parents=True, exist_ok=True)
        product = args.product.resolve()
        plugins = json.loads((product / "profile.json").read_text())["Plugins"]
        if "web" in plugins:
            if not args.web:
                parser.error("--web is required for a browser product")
            (work / "web").mkdir()
            (work / "web" / "dist").symlink_to(product / "web/dist", target_is_directory=True)
        postgres = TestPostgres()
        control = f"127.0.0.1:{free_port()}"
        config, url = write_config(work, free_port(), database=postgres.server, control=control)
        server = product / "grasp"
        check_nonempty_database(server, config, work, postgres)
        with (output / "server.log").open("w") as log:
            key = secrets.token_hex(32)
            guest, reader = f"127.0.0.1:{free_port()}", f"127.0.0.1:{free_port()}"
            gateway_env = dict(SAFE_ENV, SBGW_BOOTSTRAP_ADDR=guest, SBGW_BOOTSTRAP_URL="http://" + guest,
                              SBGW_BOOTSTRAP_SOURCE="http://" + reader, SBGW_CONTROL_ADDR=control, SBGW_POOL_ID="local", SBGW_RUNNER_ADDR=f"127.0.0.1:{free_port()}", SBGW_RUNNER_URL="wss://pool.invalid/runner",
                              SBGW_API_KEYS=key, **postgres.gateway)
            gateway = subprocess.Popen([args.gateway.resolve()], cwd=work, env=gateway_env, stdout=log, stderr=subprocess.STDOUT)
            process = subprocess.Popen([server, config], cwd=work, env=dict(SAFE_ENV, GRASP_GATEWAY_SECRET=key, GRASP_BOOTSTRAP_ADDR=reader), stdout=log, stderr=subprocess.STDOUT)
            try:
                wait_ready(url, process, args.timeout)
                check_page_harness(url, product, plugins)
                setup_code = subprocess.run([server, "setup-code", config], cwd=work, env=SAFE_ENV, check=True,
                                            capture_output=True, text=True).stdout.strip()
                if "web" not in plugins:
                    exercise_api(url, setup_code, plugins)
                    return 0
                settings = work / "browser.json"
                settings.write_text(json.dumps({
                    "base": url, "plugins": plugins, "setupCode": setup_code, "web": str(args.web.resolve()), "output": str(output),
                    "username": "smoke-admin", "password": "real-backend-" + secrets.token_hex(8),
                }))
                settings.chmod(0o600)
                env = SAFE_ENV | {key: os.environ[key] for key in BROWSER_ENV if key in os.environ}
                result = subprocess.run(["node", HERE / "real-backend-smoke.mjs", settings], env=env, check=False)
            except (RuntimeError, subprocess.CalledProcessError) as error:
                print(f"real-backend-smoke: {error}; see {output / 'server.log'}", file=sys.stderr)
                return 1
            finally:
                process.terminate()
                try:
                    process.wait(timeout=30)
                except subprocess.TimeoutExpired:
                    process.kill()
                    process.wait()
                gateway.terminate()
                try:
                    gateway.wait(timeout=20)
                except subprocess.TimeoutExpired:
                    gateway.kill()
                    gateway.wait()
        if result.returncode:
            print(f"real-backend-smoke: browser checks failed; see {output}", file=sys.stderr)
        return result.returncode


if __name__ == "__main__":
    sys.exit(main())
