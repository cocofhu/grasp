#!/usr/bin/env python3
"""Launch the exact Agent E2E server with its disposable database settings."""

import json
import os
from pathlib import Path
import sys


runner = Path(sys.argv[0]).resolve()
settings = json.loads(runner.with_name("database.json").read_text(encoding="utf-8"))
binary = Path(settings["binary"]).resolve(strict=True)
environment = os.environ.copy()
environment["GRASP_DB_DRIVER"] = settings["driver"]
environment["GRASP_DB_DSN"] = settings.get("dsn", "")
if settings["driver"] != "sqlite":
    environment["GRASP_SECRETS_KEY"] = settings["secrets_key"]
os.execve(binary, [str(binary), *sys.argv[1:]], environment)
