#!/usr/bin/env bash
set -eu

COMPOSE_FILE="${COMPOSE_FILE:-compose.release.yaml}"
EVIDENCE_DIR="${EVIDENCE_DIR:-release-evidence}"
mkdir -p "$EVIDENCE_DIR"
LOG="$EVIDENCE_DIR/smoke.log"

require_digest() {
  name="$1"
  value="$(eval "printf '%s' \"\${$name:-}\"")"
  case "$value" in
    *@sha256:????????????????????????????????????????????????????????????????) ;;
    *)
      printf '%s must be an immutable @sha256 image reference\n' "$name" >&2
      exit 2
      ;;
  esac
}

require_digest GRASP_IMAGE
require_digest SANDBOX_GATEWAY_IMAGE
require_digest SANDBOX_IMAGE

# The gateway owns the sandbox image: compose.release.yaml passes SANDBOX_IMAGE
# to it as SBGW_DOCKER_IMAGE, and doctor reports it from /api/v1/capabilities.

# Internal, short-lived authentication for the loopback doctor control plane.
# It is generated automatically and deliberately omitted from smoke evidence.
GRASP_DOCTOR_TOKEN="${GRASP_DOCTOR_TOKEN:-$(od -An -N32 -tx1 /dev/urandom | tr -d ' \n')}"
export GRASP_DOCTOR_TOKEN

GRASP_LOCALDATA_DIR="$(mktemp -d /tmp/grasp-smoke-XXXXXXXX)"
project="$(basename "$GRASP_LOCALDATA_DIR" | tr '[:upper:]' '[:lower:]')"
export GRASP_LOCALDATA_DIR
GRASP_GATEWAY_SECRET="$(openssl rand -hex 32)"
export GRASP_GATEWAY_SECRET
GRASP_SECRETS_KEY="$(openssl rand -base64 32)"
export GRASP_SECRETS_KEY
# shellcheck source=scripts/local-storage.sh
source scripts/local-storage.sh
prepare_local_storage "$GRASP_LOCALDATA_DIR"
bash scripts/runner-tls.sh "$GRASP_LOCALDATA_DIR/runner-tls"
unset GRASP_PG_ADMIN_PASSWORD GRASP_PG_SERVER_PASSWORD GRASP_PG_GATEWAY_PASSWORD
bash deploy/postgres/credentials.sh "$GRASP_LOCALDATA_DIR/postgres.env"

compose() {
  docker compose --env-file "$GRASP_LOCALDATA_DIR/postgres.env" -p "$project" -f "$COMPOSE_FILE" "$@"
}

cleanup() {
  compose down --volumes --remove-orphans >>"$LOG" 2>&1 || true
  if ! rm -rf -- "$GRASP_LOCALDATA_DIR"; then
    sudo rm -rf -- "$GRASP_LOCALDATA_DIR"
  fi
}
trap cleanup EXIT INT TERM

{
  printf 'Grasp release smoke\n'
  printf 'started_utc=%s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)"
  printf 'kernel=%s\n' "$(uname -srmo)"
  docker version --format 'docker_client={{.Client.Version}} docker_server={{.Server.Version}}'
  docker compose version
  printf 'grasp_image=%s\n' "$GRASP_IMAGE"
  printf 'gateway_image=%s\n' "$SANDBOX_GATEWAY_IMAGE"
  printf 'sandbox_image=%s\n' "$SANDBOX_IMAGE"
} >"$LOG"

compose config --quiet >>"$LOG" 2>&1
# Pull the large sandbox image before starting the stack. This keeps the
# sandbox cold-start out of the doctor's readiness timeout and records the
# download separately in the evidence log.
printf 'sandbox_pull_started_utc=%s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)" >>"$LOG"
docker pull "$SANDBOX_IMAGE" >>"$LOG" 2>&1
printf 'sandbox_pull_completed_utc=%s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)" >>"$LOG"
compose pull >>"$LOG" 2>&1
compose up -d --wait >>"$LOG" 2>&1

# Keep the one-time code, password, and session cookie out of release evidence.
setup_code="$(compose exec -T grasp /app/grasp-server setup-code 2>>"$LOG")"
GRASP_SMOKE_SETUP_CODE="$setup_code" python3 - "${GRASP_PORT:-8080}" >>"$LOG" 2>&1 <<'PY'
import http.cookiejar
import json
import os
import secrets
import sys
import urllib.error
import urllib.request

base = "http://127.0.0.1:" + sys.argv[1] + "/api/auth/"
client = urllib.request.build_opener(
    urllib.request.ProxyHandler({}),
    urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()),
)


def request(path, expected, payload=None):
    data = None if payload is None else json.dumps(payload).encode()
    req = urllib.request.Request(base + path, data, {"Content-Type": "application/json"})
    try:
        res = client.open(req, timeout=8)
    except urllib.error.HTTPError as err:
        res = err
    with res:
        if res.code != expected:
            raise RuntimeError(f"{path} returned {res.code}, expected {expected}")
        return json.load(res)


if not request("setup", 200)["required"]:
    raise RuntimeError("the fresh database did not require setup")
credentials = {
    "setupCode": os.environ["GRASP_SMOKE_SETUP_CODE"],
    "username": "release-smoke",
    "password": secrets.token_urlsafe(24),
}
request("setup", 201, credentials)
session = request("me", 200)
if session["username"] != credentials["username"] or not session["is_admin"]:
    raise RuntimeError("setup did not establish an administrator session")
request("setup", 409, credentials)
if request("setup", 200)["required"]:
    raise RuntimeError("setup remained enabled after creating the administrator")
print("first_admin_setup=passed")
PY
unset setup_code

compose exec -T grasp \
  /app/grasp doctor --run-demo --timeout 5m >>"$LOG" 2>&1
compose ps >>"$LOG" 2>&1

printf 'completed_utc=%s\nresult=passed\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)" >>"$LOG"
printf 'release smoke passed; evidence: %s\n' "$LOG"
