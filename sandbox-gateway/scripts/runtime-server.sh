#!/usr/bin/env bash
# Simulate the pool Gateway's runtime-only manifest and pinned download.
set -euo pipefail
exec python3 - "$@" <<'PY'
import hashlib, http.server, json, sys
from pathlib import Path

bundle, port, token = sys.argv[1], sys.argv[2], sys.argv[3]
def sha(data):
    return hashlib.sha256(data).hexdigest()

data = Path(bundle).read_bytes()
manifest = json.dumps(dict(pool="ci", instance="ci-guest", generation="ci", batch=sha(b"ci"),
                           files=[dict(role="runtime", sha256=sha(data), size=len(data))])).encode()
route = "/bootstrap/ci-guest/resume/" + sha(manifest)
if port == "--path":
    print(route)
    sys.exit(0)

class H(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        if self.headers.get("Authorization") != "Bearer " + token:
            self.send_response(401)
            self.end_headers()
            return
        body = {route: manifest, route + "/runtime/" + sha(data): data}.get(self.path)
        if body is None:
            self.send_error(404)
            return
        self.send_response(200)
        self.send_header("Content-Type", "application/gzip")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, fmt, *args):
        sys.stderr.write("runtime-server: " + (fmt % args) + "\n")

http.server.ThreadingHTTPServer(("0.0.0.0", int(port)), H).serve_forever()
PY
