#!/usr/bin/env python3
"""Exercise one built product against a standalone Runner and a fresh SQLite installation.

Products with Web run the real browser journey. Server-only builds use an HTTP
cookie jar to check installation, project idempotency and actual plugin routes.
"""

import argparse
from contextlib import closing
import json
import os
from pathlib import Path
import secrets
import sqlite3
import subprocess
import sys
import tempfile

from backend_probe import SAFE_ENV, check_page_harness, exercise_api, free_port, wait_ready, write_config


HERE = Path(__file__).resolve().parent
BROWSER_ENV = ("PLAYWRIGHT_BROWSERS_PATH", "DISPLAY", "XAUTHORITY")


def check_incompatible_database(server, work):
    """A fresh installation must never make an older database look compatible."""
    legacy = work / "previous"
    legacy.mkdir()
    config, _ = write_config(legacy, free_port())
    path = legacy / "data" / "grasp.db"
    with closing(sqlite3.connect(path)) as db:
        db.execute("CREATE TABLE retained (id INTEGER PRIMARY KEY, message TEXT)")
        db.execute("INSERT INTO retained VALUES (1, 'keep this message')")
        db.commit()
    attempt = subprocess.run([server, config], cwd=legacy, env=SAFE_ENV, timeout=25,
                             text=True, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
    if attempt.returncode == 0 or "an empty Grasp database is required" not in attempt.stdout:
        raise RuntimeError("expected the server to reject the incompatible database")
    with closing(sqlite3.connect(f"file:{path}?mode=ro", uri=True)) as db:
        tables = db.execute("SELECT name FROM sqlite_master WHERE type='table'").fetchall()
        rows = db.execute("SELECT * FROM retained").fetchall()
        if tables != [("retained",)] or rows != [(1, "keep this message")]:
            raise RuntimeError("server changed incompatible data")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--runner", required=True, type=Path, help="built Runner binary")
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
        config, url = write_config(work, free_port())
        server = product / "grasp"
        check_incompatible_database(server, work)
        with (output / "server.log").open("w") as log:
            key = secrets.token_hex(32)
            runner_env = dict(SAFE_ENV, GRASP_RUNNER_ID="local", GRASP_RUNNER_SERVERS=url,
                              SBGW_DB_PATH=str(work / "runner.db"), SBGW_API_KEYS=key)
            runner = subprocess.Popen([args.runner.resolve()], cwd=work, env=runner_env, stdout=log, stderr=subprocess.STDOUT)
            process = subprocess.Popen([server, config], cwd=work, env=dict(SAFE_ENV, GRASP_RUNNER_SECRET=key), stdout=log, stderr=subprocess.STDOUT)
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
                runner.terminate()
                try:
                    runner.wait(timeout=20)
                except subprocess.TimeoutExpired:
                    runner.kill()
                    runner.wait()
        if result.returncode:
            print(f"real-backend-smoke: browser checks failed; see {output}", file=sys.stderr)
        return result.returncode


if __name__ == "__main__":
    sys.exit(main())
