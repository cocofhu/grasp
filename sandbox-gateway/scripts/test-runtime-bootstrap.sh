#!/usr/bin/env bash
# Unit smoke for the runtime bundle contract: grasp-bootstrap.sh (install,
# version checks, fetch) and services.sh (start/restart --if-idle/stop).
# Needs bash, curl, python3; no Docker, no Go.
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
REPO="$(cd "$ROOT/.." && pwd)"
SCRIPTS="$ROOT/sandbox/scripts"
BOOTSTRAP="$SCRIPTS/grasp-bootstrap.sh"
SERVICES="$SCRIPTS/services.sh"
BUILD="$REPO/scripts/build-sandbox-runtime.sh"
TMP="$(mktemp -d)"
PIDS=()
cleanup() {
  local p
  for p in "${PIDS[@]}"; do kill "$p" 2>/dev/null || true; done
  [ -f "$TMP/run/backend.pid" ] && kill "$(cat "$TMP/run/backend.pid")" 2>/dev/null || true
  rm -rf "$TMP"
}
trap cleanup EXIT

fail() { echo "FAIL: $*" >&2; exit 1; }
pass() { echo "ok - $*"; }

free_port() { python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1])'; }

wait_port() {
  local i
  for i in $(seq 1 50); do
    (echo >/dev/tcp/127.0.0.1/"$1") >/dev/null 2>&1 && return 0
    sleep 0.1
  done
  return 1
}

# --- runtime_digest must be byte-identical in the build script and bootstrap.
extract_digest() { sed -n '/^runtime_digest() {/,/^}/p' "$1"; }
[ -n "$(extract_digest "$BUILD")" ] || fail "runtime_digest not found in build script"
diff <(extract_digest "$BUILD") <(extract_digest "$BOOTSTRAP") >/dev/null ||
  fail "runtime_digest differs between build-sandbox-runtime.sh and grasp-bootstrap.sh"
pass "runtime_digest identical"
eval "$(extract_digest "$BUILD")"

case "$(uname -m)" in
  x86_64|amd64) ARCH=amd64 ;;
  aarch64|arm64) ARCH=arm64 ;;
  *) ARCH="$(uname -m)" ;;
esac

# make_bundle OUT TAG [MIN_IMAGE] [ARCH] [VERSION_OVERRIDE]
make_bundle() {
  local out="$1" tag="$2" min="${3:-1}" arch="${4:-$ARCH}" override="${5:-}" d version
  d="$(mktemp -d "$TMP/b.XXXXXX")"
  mkdir -p "$d/scripts" "$d/bin"
  printf '#!/bin/bash\necho "STARTUP-OK %s"\n' "$tag" >"$d/scripts/startup.sh"
  cp "$SERVICES" "$d/scripts/services.sh"
  printf '#!/bin/bash\necho %s\n' "$tag" >"$d/bin/backend"
  chmod 0755 "$d/scripts/startup.sh" "$d/scripts/services.sh" "$d/bin/backend"
  version="$(runtime_digest "$d")"
  [ -n "$override" ] && version="$override"
  printf 'version=%s\narch=%s\nmin_image=%s\n' "$version" "$arch" "$min" >"$d/MANIFEST"
  tar -C "$d" -czf "$out" .
  rm -rf "$d"
  echo "$version"
}

export GRASP_RUNTIME_ROOT="$TMP/opt"
export GRASP_IMAGE_LEVEL_FILE="$TMP/image-level"
# The skip path is what this smoke asserts. A developer shell may export it.
unset PREVIEW_DIRECT
echo 1 >"$GRASP_IMAGE_LEVEL_FILE"

rc=0; bash "$BOOTSTRAP" bogus 2>/dev/null || rc=$?
[ "$rc" = 2 ] || fail "usage exit=$rc"
rc=0; bash "$BOOTSTRAP" version 2>/dev/null || rc=$?
[ "$rc" = 1 ] || fail "version before install exit=$rc"
pass "usage and empty version"

# --- install-stdin, switch, keep current + previous only.
V1="$(make_bundle "$TMP/v1.tgz" one)"
V2="$(make_bundle "$TMP/v2.tgz" two)"
V3="$(make_bundle "$TMP/v3.tgz" three)"
[ "$(bash "$BOOTSTRAP" install-stdin <"$TMP/v1.tgz")" = "$V1" ] || fail "install v1"
[ "$(bash "$BOOTSTRAP" version)" = "$V1" ] || fail "version v1"
[ "$(readlink "$GRASP_RUNTIME_ROOT/current")" = "$V1" ] || fail "current -> v1"
[ "$(bash "$BOOTSTRAP" install-stdin <"$TMP/v1.tgz")" = "$V1" ] || fail "reinstall v1"
bash "$BOOTSTRAP" install-stdin <"$TMP/v2.tgz" >/dev/null
bash "$BOOTSTRAP" install-stdin <"$TMP/v3.tgz" >/dev/null
[ "$(bash "$BOOTSTRAP" version)" = "$V3" ] || fail "version v3"
[ -d "$GRASP_RUNTIME_ROOT/$V2" ] || fail "previous version should be kept"
[ ! -d "$GRASP_RUNTIME_ROOT/$V1" ] || fail "older versions should be pruned"
[ -z "$(find "$GRASP_RUNTIME_ROOT" -maxdepth 1 -name '.incoming.*')" ] || fail "incoming dirs left behind"
pass "install-stdin switches current and prunes"

# --- rejected bundles leave current untouched.
expect_reject() {
  local want="$1" file="$2" what="$3" rc=0
  bash "$BOOTSTRAP" install-stdin <"$file" >/dev/null 2>"$TMP/err" || rc=$?
  [ "$rc" = "$want" ] || fail "$what: exit=$rc want $want ($(cat "$TMP/err"))"
  [ "$(bash "$BOOTSTRAP" version)" = "$V3" ] || fail "$what changed current"
}
make_bundle "$TMP/tampered.tgz" four 1 "$ARCH" "$(printf 'f%.0s' $(seq 1 64))" >/dev/null
expect_reject 1 "$TMP/tampered.tgz" "digest mismatch"
make_bundle "$TMP/old-image.tgz" five 999 >/dev/null
expect_reject 4 "$TMP/old-image.tgz" "min_image too high"
grep -q "请重建沙箱镜像" "$TMP/err" || fail "min_image message"
make_bundle "$TMP/arch.tgz" six 1 sparc >/dev/null
expect_reject 1 "$TMP/arch.tgz" "arch mismatch"
mkdir -p "$TMP/nomani" && echo x >"$TMP/nomani/a" && tar -C "$TMP/nomani" -czf "$TMP/nomani.tgz" .
expect_reject 1 "$TMP/nomani.tgz" "missing MANIFEST"
echo "not a tgz" >"$TMP/junk.tgz"
expect_reject 1 "$TMP/junk.tgz" "not a tgz"
rm -f "$GRASP_IMAGE_LEVEL_FILE"
expect_reject 4 "$TMP/v2.tgz" "missing image level"
echo 1 >"$GRASP_IMAGE_LEVEL_FILE"
pass "invalid bundles rejected"

# --- fetch: URL required, Bearer header, exec startup.sh, token never logged.
rc=0; GRASP_BOOTSTRAP_FORCE_FETCH=1 env -u GRASP_RUNTIME_URL bash "$BOOTSTRAP" fetch 2>"$TMP/err" || rc=$?
[ "$rc" = 1 ] && grep -q GRASP_RUNTIME_URL "$TMP/err" || fail "fetch without URL exit=$rc"

PORT="$(free_port)"
TOKEN="tok-$RANDOM-$RANDOM-secret"
V4="$(make_bundle "$TMP/v4.tgz" four)"
bash "$ROOT/scripts/runtime-server.sh" "$TMP/v4.tgz" "$PORT" "$TOKEN" 2>/dev/null &
PIDS+=($!)
wait_port "$PORT" || fail "runtime server did not start"
URL="http://127.0.0.1:$PORT/sandbox-inject/abc.tgz"

rc=0
GRASP_BOOTSTRAP_FORCE_FETCH=1 GRASP_RUNTIME_URL="$URL" SANDBOX_INJECT_HEADERS="Authorization: Bearer wrong" GRASP_BOOTSTRAP_ATTEMPTS=1 \
  bash "$BOOTSTRAP" fetch >/dev/null 2>&1 || rc=$?
[ "$rc" = 1 ] || fail "wrong token exit=$rc"
[ "$(bash "$BOOTSTRAP" version)" = "$V3" ] || fail "failed fetch changed current"

out="$(GRASP_BOOTSTRAP_FORCE_FETCH=1 GRASP_RUNTIME_URL="$URL" SANDBOX_INJECT_HEADERS="Authorization: Bearer $TOKEN" bash "$BOOTSTRAP" fetch 2>&1)"
grep -q "STARTUP-OK four" <<<"$out" || fail "fetch did not exec startup.sh: $out"
! grep -q "$TOKEN" <<<"$out" || fail "token leaked into fetch output"
[ "$(bash "$BOOTSTRAP" version)" = "$V4" ] || fail "fetch did not install v4"
out="$(GRASP_BOOTSTRAP_FORCE_FETCH=1 GRASP_RUNTIME_URL="$URL" SANDBOX_INJECT_HEADERS="Authorization: Bearer $TOKEN" GRASP_BOOTSTRAP_NO_EXEC=1 bash "$BOOTSTRAP" fetch 2>&1)"
! grep -q "STARTUP-OK" <<<"$out" || fail "GRASP_BOOTSTRAP_NO_EXEC still exec'd"
pass "fetch"

# A stopped container can resume with an expired/unreachable first-boot URL.
out="$(GRASP_RUNTIME_URL="http://127.0.0.1:1/expired.tgz" GRASP_BOOTSTRAP_ATTEMPTS=1 bash "$BOOTSTRAP" fetch 2>&1)"
grep -q "STARTUP-OK four" <<<"$out" || fail "cached resume did not start: $out"
! grep -q "下载运行时包" <<<"$out" || fail "cached resume tried the expired URL"
pass "resume uses verified installed runtime without first-boot credentials"

# Corrupt cache must not execute. Failed recovery keeps workspace data intact.
mkdir -p "$TMP/resident-workspace"
echo "uncommitted output" >"$TMP/resident-workspace/output.txt"
echo "# corruption" >>"$GRASP_RUNTIME_ROOT/current/scripts/startup.sh"
rc=0
GRASP_RUNTIME_URL="http://127.0.0.1:1/expired.tgz" GRASP_BOOTSTRAP_ATTEMPTS=1 \
  bash "$BOOTSTRAP" fetch >"$TMP/failed-resume" 2>&1 || rc=$?
[ "$rc" = 1 ] || fail "corrupt cached runtime was executed"
! grep -q "STARTUP-OK" "$TMP/failed-resume" || fail "corrupt startup executed"
[ "$(cat "$TMP/resident-workspace/output.txt")" = "uncommitted output" ] || fail "failed resume damaged workspace"
pass "invalid cache fails without deleting workspace"

# --- services.sh with a fake backend that answers /api/runtime/busy.
mkdir -p "$TMP/bin" "$TMP/share/web" "$TMP/run" "$TMP/ws"
cat >"$TMP/bin/backend" <<'EOF'
#!/bin/bash
port=""
while [ $# -gt 0 ]; do [ "$1" = -listen ] && port="${2##*:}"; shift; done
exec python3 -c '
import http.server, sys
port, busy = int(sys.argv[1]), sys.argv[2]
class H(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        body = open(busy, "rb").read() if self.path == "/api/runtime/busy" else b"{}"
        self.send_response(200); self.end_headers(); self.wfile.write(body)
    def log_message(self, *a): pass
http.server.HTTPServer(("127.0.0.1", port), H).serve_forever()
' "$port" "$BUSY_FILE"
EOF
chmod +x "$TMP/bin/backend"
BPORT="$(free_port)"
export GRASP_RUNTIME_RUN_DIR="$TMP/run" GRASP_RUNTIME_BIN_DIR="$TMP/bin" GRASP_RUNTIME_SHARE_DIR="$TMP/share"
export GRASP_SERVICES_WAIT=10
# BUSY_FILE / port / workspace come from the env file, as for an SSH session.
{
  echo "declare -x BUSY_FILE=\"$TMP/busy\""
  echo "declare -x ACP_BRIDGE_PORT=\"$BPORT\""
  echo "declare -x WORKSPACE_DIR=\"$TMP/ws\""
} >"$TMP/run/env"
echo '{"busy":false}' >"$TMP/busy"
svc() { bash "$SERVICES" "$@" >>"$TMP/services.out" 2>&1; }

rc=0; svc bogus backend || rc=$?; [ "$rc" = 2 ] || fail "services usage exit=$rc"
rc=0; svc start nothing || rc=$?; [ "$rc" = 2 ] || fail "services bad name exit=$rc"
svc start backend
wait_port "$BPORT" || fail "backend did not listen"
[ "$(bash "$SERVICES" status backend)" = "backend: running" ] || fail "status running"
svc start backend
grep -q "already running" "$TMP/services.out" || fail "second start should be a no-op"
PID1="$(cat "$TMP/run/backend.pid")"

echo '{"busy":true,"reason":"turn:default"}' >"$TMP/busy"
rc=0; svc restart backend --if-idle || rc=$?
[ "$rc" = 3 ] || fail "busy restart exit=$rc"
[ "$(cat "$TMP/run/backend.pid")" = "$PID1" ] || fail "busy restart must not restart"

echo '{"busy":false,"reason":""}' >"$TMP/busy"
svc restart backend --if-idle || fail "idle restart failed: $(cat "$TMP/services.out")"
PID2="$(cat "$TMP/run/backend.pid")"
[ "$PID2" != "$PID1" ] || fail "idle restart kept the old pid"
! kill -0 "$PID1" 2>/dev/null || fail "old backend still alive"
wait_port "$BPORT" || fail "restarted backend not listening"

svc stop backend
[ "$(bash "$SERVICES" status backend)" = "backend: stopped" ] || fail "status stopped"
! kill -0 "$PID2" 2>/dev/null || fail "backend still alive after stop"

# The hot update can retry a transient x11vnc control failure when the backend starts.
export VNC_PID_DIR="$TMP/vnc"
mkdir -p "$VNC_PID_DIR"
echo "$$" >"$VNC_PID_DIR/x11vnc.pid"
cat >"$TMP/bin/x11vnc" <<'EOF'
#!/bin/sh
if [ ! -f "$VNC_PID_DIR/first-attempt" ]; then
  echo "$*" >"$VNC_PID_DIR/first-attempt"
  exit 1
fi
echo "$*" >"$VNC_PID_DIR/retry"
EOF
chmod +x "$TMP/bin/x11vnc"
PATH="$TMP/bin:$PATH" svc restart preview-inject || fail "preview-inject without PREVIEW_DIRECT should skip"
vnc_args="-display ${DISPLAY:-:99} -sync -R seldir:recv"
[ "$(cat "$VNC_PID_DIR/first-attempt")" = "$vnc_args" ] || fail "running x11vnc clipboard direction"
grep -q "could not update the running x11vnc" "$TMP/services.out" || fail "missing x11vnc warning"
PATH="$TMP/bin:$PATH" svc restart backend --if-idle || fail "restart of a stopped backend should start it"
wait_port "$BPORT" || fail "backend not listening after restart from stopped"
[ "$(cat "$VNC_PID_DIR/retry")" = "$vnc_args" ] || fail "backend did not retry x11vnc clipboard direction"
svc stop backend

mv "$TMP/bin/backend" "$TMP/bin/backend.off"
rc=0; svc start backend || rc=$?; [ "$rc" = 1 ] || fail "missing binary exit=$rc"
mv "$TMP/bin/backend.off" "$TMP/bin/backend"

svc start preview-inject
grep -q "PREVIEW_DIRECT not set" "$TMP/services.out" || fail "preview-inject skip message"
[ "$(bash "$SERVICES" status preview-inject)" = "preview-inject: stopped" ] || fail "preview-inject status"
[ $((8#$(stat -c %a "$TMP/run") & 8#077)) = 0 ] || fail "run dir must not be group/other accessible"

unset E2B_SANDBOX
svc start memory-cap
grep -q "not an E2B VM guest, memory-cap skipped" "$TMP/services.out" || fail "memory-cap must skip outside E2B"
[ "$(bash "$SERVICES" status memory-cap)" = "memory-cap: stopped" ] || fail "memory-cap status outside E2B"
pass "services.sh"

# --- memory-cap.sh against fake procfs / cgroup files.
MEMCAP="$SCRIPTS/memory-cap.sh"
mkdir -p "$TMP/proc/sys/vm"
printf 'Active(file):     614400 kB\nInactive(file):   409600 kB\n' >"$TMP/proc/meminfo"
echo 0 >"$TMP/proc/sys/vm/compaction_proactiveness"
# 1024 order-0 pages (4 MiB) + 64 order-8 blocks (64 MiB) fragmented; order 9+ ignored.
echo 'Node 0, zone   Normal   1024 0 0 0 0 0 0 0 64 500 900' >"$TMP/proc/buddyinfo"
: >"$TMP/proc/sys/vm/compact_memory"
: >"$TMP/reclaim"
memcap() {
  E2B_SANDBOX=true GRASP_MEMORY_CAP_PROC="$TMP/proc" GRASP_MEMORY_CAP_RECLAIM="$TMP/reclaim" \
    GRASP_MEMORY_CAP_INTERVAL=1 bash "$MEMCAP" "$@"
}
GRASP_MEMORY_CAP_MIB=512 memcap once >/dev/null || fail "memory-cap once failed"
[ "$(cat "$TMP/reclaim")" = "488M" ] || fail "memory-cap reclaim=$(cat "$TMP/reclaim") want 488M"
[ "$(cat "$TMP/proc/sys/vm/compaction_proactiveness")" = 20 ] || fail "memory-cap must enable proactive compaction"
[ ! -s "$TMP/proc/sys/vm/compact_memory" ] || fail "memory-cap must not compact 68 MiB of fragments"
: >"$TMP/reclaim"
GRASP_MEMORY_CAP_MIB=960 GRASP_MEMORY_CAP_FRAG_MIB=60 memcap once >/dev/null
[ ! -s "$TMP/reclaim" ] || fail "memory-cap must not reclaim within slack"
[ "$(cat "$TMP/proc/sys/vm/compact_memory")" = 1 ] || fail "memory-cap must compact fragments above the threshold"
GRASP_MEMORY_CAP_MIB=0 memcap once | grep -q skipped || fail "GRASP_MEMORY_CAP_MIB=0 must disable"
E2B_SANDBOX='' GRASP_MEMORY_CAP_RECLAIM="$TMP/reclaim" bash "$MEMCAP" once | grep -q skipped || fail "memory-cap must skip outside E2B"
rc=0; memcap bogus 2>/dev/null || rc=$?; [ "$rc" = 2 ] || fail "memory-cap usage exit=$rc"

export E2B_SANDBOX=true GRASP_MEMORY_CAP_PROC="$TMP/proc" GRASP_MEMORY_CAP_RECLAIM="$TMP/reclaim" GRASP_MEMORY_CAP_INTERVAL=1
export GRASP_SERVICES_SYSTEMD=0
svc start memory-cap
[ "$(bash "$SERVICES" status memory-cap)" = "memory-cap: running" ] || fail "memory-cap not running"
MPID1="$(cat "$TMP/run/memory-cap.pid")"
svc restart memory-cap
MPID2="$(cat "$TMP/run/memory-cap.pid")"
[ "$MPID2" != "$MPID1" ] && ! kill -0 "$MPID1" 2>/dev/null || fail "memory-cap restart kept the old process"
svc stop memory-cap
! kill -0 "$MPID2" 2>/dev/null || fail "memory-cap still alive after stop"

# systemd guests: a transient unit that restarts and is shielded from the OOM killer.
mkdir -p "$TMP/fakebin"
cat >"$TMP/fakebin/systemd-run" <<'EOF'
#!/bin/bash
printf '%s\n' "$@" >"$FAKE_SYSTEMD/run.args"
echo active >"$FAKE_SYSTEMD/state"
EOF
cat >"$TMP/fakebin/systemctl" <<'EOF'
#!/bin/bash
echo "$*" >>"$FAKE_SYSTEMD/systemctl.log"
case "$1" in
  is-active) [ "$(cat "$FAKE_SYSTEMD/state" 2>/dev/null)" = active ] ;;
  stop) echo inactive >"$FAKE_SYSTEMD/state" ;;
esac
EOF
chmod +x "$TMP/fakebin/systemd-run" "$TMP/fakebin/systemctl"
mkdir -p "$TMP/systemd"
export GRASP_SERVICES_SYSTEMD=1 FAKE_SYSTEMD="$TMP/systemd" PATH="$TMP/fakebin:$PATH"
svc start memory-cap
for want in --unit=grasp-memory-cap Restart=always OOMScoreAdjust=-1000 E2B_SANDBOX=true GRASP_MEMORY_CAP_INTERVAL=1 "$SCRIPTS/memory-cap.sh" run; do
  grep -qxF -- "$want" "$TMP/systemd/run.args" || fail "systemd-run missing $want"
done
[ "$(bash "$SERVICES" status memory-cap)" = "memory-cap: running" ] || fail "systemd memory-cap status"
svc start memory-cap
grep -q "memory-cap already running" "$TMP/services.out" || fail "systemd start must be a no-op while active"
svc restart memory-cap
grep -q "^stop grasp-memory-cap" "$TMP/systemd/systemctl.log" || fail "systemd restart must stop the unit"
[ "$(bash "$SERVICES" status memory-cap)" = "memory-cap: running" ] || fail "systemd restart must start the unit"
svc stop memory-cap
[ "$(bash "$SERVICES" status memory-cap)" = "memory-cap: stopped" ] || fail "systemd memory-cap stop"
PATH="${PATH#"$TMP/fakebin:"}"
unset E2B_SANDBOX GRASP_MEMORY_CAP_PROC GRASP_MEMORY_CAP_RECLAIM GRASP_MEMORY_CAP_INTERVAL GRASP_SERVICES_SYSTEMD FAKE_SYSTEMD
pass "memory-cap.sh"

echo "test-runtime-bootstrap: all passed"
