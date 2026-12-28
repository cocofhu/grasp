#!/bin/bash
# Sandbox image entrypoint. The image only provides the environment; Grasp's
# scripts and programs come as a runtime bundle delivered by the pool Gateway
# (built by scripts/build-sandbox-runtime.sh). This script installs a bundle
# under /opt/grasp-runtime/<version>, points /opt/grasp-runtime/current at it
# and, on container start, hands off to its startup.sh.
#
# Subcommands and exit codes are a contract with the Grasp server; changing
# them requires bumping sandbox-gateway/sandbox/IMAGE_LEVEL.
#   fetch          download GRASP_RUNTIME_URL (headers: SANDBOX_INJECT_HEADERS),
#                  install it, exec current/scripts/startup.sh
#   install-stdin  install a bundle read from stdin, print its version
#   version        print the installed (current) version
# Exit: 0 ok · 1 failed · 2 usage · 4 bundle needs a newer image (min_image)
set -euo pipefail

ROOT="${GRASP_RUNTIME_ROOT:-/opt/grasp-runtime}"
LEVEL_FILE="${GRASP_IMAGE_LEVEL_FILE:-/etc/grasp-image-level}"

log() { echo "grasp-bootstrap: $*" >&2; }

# Keep runtime_digest byte-identical with scripts/build-sandbox-runtime.sh.
runtime_digest() {
  (
    cd "$1"
    find . -type f ! -path ./MANIFEST -print0 | LC_ALL=C sort -z | xargs -0 sha256sum
    find . -type f -perm -u+x ! -path ./MANIFEST | LC_ALL=C sort
  ) | sha256sum | cut -c1-64
}

manifest_get() { sed -n "s/^$2=//p" "$1/MANIFEST" | head -n 1; }

machine_arch() {
  case "$(uname -m)" in
    x86_64|amd64) echo amd64 ;;
    aarch64|arm64) echo arm64 ;;
    *) uname -m ;;
  esac
}

# install_tgz FILE: prints the installed version; returns 4 when the image is too old.
install_tgz() {
  local tgz="$1" tmp version arch min level prev
  mkdir -p "$ROOT"
  tmp="$(mktemp -d "$ROOT/.incoming.XXXXXX")"
  if ! tar -xzf "$tgz" -C "$tmp" 2>/dev/null || [ ! -f "$tmp/MANIFEST" ]; then
    rm -rf "$tmp"
    log "运行时包无效（不是 tgz 或缺少 MANIFEST）"
    return 1
  fi
  version="$(manifest_get "$tmp" version)"
  arch="$(manifest_get "$tmp" arch)"
  min="$(manifest_get "$tmp" min_image)"
  level="$(tr -d '[:space:]' <"$LEVEL_FILE" 2>/dev/null || true)"
  [[ "$level" =~ ^[0-9]+$ ]] || level=0
  if ! [[ "$min" =~ ^[0-9]+$ ]] || [ "$level" -lt "$min" ]; then
    rm -rf "$tmp"
    log "运行时包需要镜像版本 ≥ ${min:-?}，当前是 ${level}，请重建沙箱镜像"
    return 4
  fi
  if [ "$arch" != "$(machine_arch)" ]; then
    rm -rf "$tmp"
    log "运行时包架构 ${arch:-?} 与本机 $(machine_arch) 不符"
    return 1
  fi
  if ! [[ "$version" =~ ^[0-9a-f]{64}$ ]] || [ "$(runtime_digest "$tmp")" != "$version" ]; then
    rm -rf "$tmp"
    log "运行时包内容与 MANIFEST 版本不符"
    return 1
  fi
  if [ ! -x "$tmp/scripts/startup.sh" ]; then
    rm -rf "$tmp"
    return 1
  fi
  if [ "${2:-}" = prepare ]; then
    # A verified replacement can repair a damaged cache with the same version.
    # Leave the active directory untouched until the whole batch is ready.
    mkdir "$BATCH/install" && mv "$tmp" "$BATCH/install/new" || { rm -rf "$tmp"; return 1; }
    echo "$version"
    return 0
  fi
  if [ -d "$ROOT/$version" ]; then
    if [ "$(runtime_digest "$ROOT/$version")" != "$version" ] || ! cmp -s "$tmp/MANIFEST" "$ROOT/$version/MANIFEST"; then
      rm -rf "$tmp"
      return 1
    fi
    rm -rf "$tmp"
  else
    mv "$tmp" "$ROOT/$version"
  fi
  prev="$(readlink "$ROOT/current" 2>/dev/null || true)"
  ln -sfn "$version" "$ROOT/.current.tmp"
  mv -Tf "$ROOT/.current.tmp" "$ROOT/current"
  local d name
  for d in "$ROOT"/*/; do
    name="$(basename "$d")"
    [ "$name" = "$version" ] || [ "$name" = "$prev" ] || [ "$name" = current ] || rm -rf "$d"
  done
  echo "$version"
}

# Resume uses the installed bundle, independently of the short-lived first-boot
# URL. Verify it before executing; a partial/corrupt install must not be trusted.
cached_runtime_valid() {
  local installed="$ROOT/current" version arch min level
  [ -f "$installed/MANIFEST" ] && [ -x "$installed/scripts/startup.sh" ] || return 1
  version="$(manifest_get "$installed" version)"
  arch="$(manifest_get "$installed" arch)"
  min="$(manifest_get "$installed" min_image)"
  level="$(tr -d '[:space:]' <"$LEVEL_FILE" 2>/dev/null || true)"
  [[ "$version" =~ ^[0-9a-f]{64}$ ]] && [[ "$min" =~ ^[0-9]+$ ]] && [[ "$level" =~ ^[0-9]+$ ]] || return 1
  [ "$arch" = "$(machine_arch)" ] && [ "$level" -ge "$min" ] || return 1
  [ "$(runtime_digest "$installed")" = "$version" ]
}

# The image and Docker's retained-container repair both ship this single file.
# Keep all downloads on the exact supplied origin (no redirects or proxies).
boot_batch() {
  python3 -I - "$ROOT" "$BATCH" "$@" <<'PY'
import gzip
import hashlib
import http.client
import json
import os
from pathlib import Path
import re
import shutil
import sys
import tarfile
import tempfile
from urllib.parse import urlsplit

root, stage = map(Path, sys.argv[1:3])
env = os.environ
digest = r"[0-9a-f]{64}"


def require(ok):
    if not ok:
        raise ValueError("invalid bootstrap input")


def read(url, suffix, limit):
    cls = {"https": http.client.HTTPSConnection, "http": http.client.HTTPConnection}[url.scheme]
    conn = cls(url.hostname, url.port, timeout=300)
    try:
        auth = env["SANDBOX_INJECT_HEADERS"]
        require(re.fullmatch(r"Authorization: Bearer [a-zA-Z0-9_-]+", auth))
        conn.request("GET", url.path + suffix, headers={"Authorization": auth.split(": ", 1)[1]})
        response = conn.getresponse()
        require(response.status == 200)
        data = response.read(limit + 1)
        require(len(data) <= limit)
        return data
    finally:
        conn.close()


def download():
    url = urlsplit(env["GRASP_RUNTIME_URL"])
    require(url.hostname and not (url.username or url.password or url.query or url.fragment))
    match = re.fullmatch(r"/bootstrap/([\w.-]+)/(full|resume)/(" + digest + ")", url.path)
    require(match and match[1] == env["GRASP_RUNNER_INSTANCE"])
    raw = read(url, "", 65536)
    require(hashlib.sha256(raw).hexdigest() == match[3])
    manifest = json.loads(raw)
    require(manifest["pool"] == env["GRASP_RUNNER_POOL"] and manifest["instance"] == match[1])
    require(manifest["generation"] == env["GRASP_RUNNER_GENERATION"] and manifest["generation"] and re.fullmatch(digest, manifest["batch"]))
    roles = [item["role"] for item in manifest["files"]]
    expected = [["git", "runtime"], ["git", "config", "runtime"]] if match[2] == "full" else [["runtime"]]
    require(roles in expected)
    for item in manifest["files"]:
        role, sha, size = item["role"], item["sha256"], item["size"]
        require(re.fullmatch(digest, sha) and size > 0)
        data = read(url, "/" + role + "/" + sha, size)
        require(len(data) == size and hashlib.sha256(data).hexdigest() == sha)
        path = stage / (role + ".tgz")
        path.write_bytes(data)
        with gzip.open(path) as stream:
            with tarfile.open(fileobj=stream, mode="r:") as archive:
                for entry in archive:
                    name = Path(entry.name)
                    require(not name.is_absolute() and ".." not in name.parts and (entry.isdir() or entry.isfile()))
            # Read through the gzip trailer even when tar ends on a block boundary.
            while stream.read(65536):
                pass
    (stage / "manifest").write_bytes(raw)


def prepare(item, target, work):
    require(not target.is_symlink())
    if item["role"] == "config" and target.is_dir():
        shutil.copytree(target, work, symlinks=True)
    else:
        work.mkdir(mode=0o700)
    with tarfile.open(stage / (item["role"] + ".tgz"), "r:gz") as archive:
        for entry in archive:
            dest = work
            for part in Path(entry.name).parts:
                dest /= part
                require(not dest.is_symlink())
            if entry.isdir():
                dest.mkdir(parents=True, exist_ok=True)
            else:
                dest.parent.mkdir(parents=True, exist_ok=True)
                with archive.extractfile(entry) as src, dest.open("wb") as out:
                    shutil.copyfileobj(src, out)
                dest.chmod(entry.mode & 0o777)
    if item["role"] == "git":
        records = json.loads((work / "git/manifest.json").read_bytes())
        require(isinstance(records, list))
        for record in records:
            index = record["index"]
            require(type(index) is int and index >= 0 and (work / f"git/{index}.secret").read_bytes().strip())


def activate(version):
    # Stage beside each destination so even separate filesystems use rename.
    pending, changed = [], []
    current = root / "current"
    previous = os.readlink(current) if current.is_symlink() else ""
    try:
        for item in json.loads((stage / "manifest").read_bytes())["files"]:
            if item["role"] == "runtime":
                continue
            target = root / ".git-input" if item["role"] == "git" else Path(item["destination"])
            require(target.is_absolute() and target != Path("/") and ".." not in target.parts)
            target.parent.mkdir(parents=True, exist_ok=True)
            temp = Path(tempfile.mkdtemp(prefix=".boot-", dir=target.parent))
            pending.append((target, temp))
            prepare(item, target, temp / "new")
        pending.append((root / version, stage / "install"))
        (stage / "current").symlink_to(version)
        for target, temp in pending:
            if target.exists():
                target.rename(temp / "previous")
            changed.append((target, temp))
            (temp / "new").rename(target)
        (stage / "current").replace(current)
    except BaseException:
        for target, temp in reversed(changed):
            if target.exists():
                target.rename(temp / "new")
            if (temp / "previous").exists():
                (temp / "previous").rename(target)
        raise
    finally:
        for _, temp in pending:
            shutil.rmtree(temp, ignore_errors=True)
    for old in root.iterdir():
        if re.fullmatch(digest, old.name) and old.name not in (version, previous):
            shutil.rmtree(old, ignore_errors=True)


try:
    download() if sys.argv[3] == "download" else activate(sys.argv[4])
except Exception:
    sys.exit("grasp-bootstrap: batch rejected")
PY
}

launch() {
  unset SANDBOX_INJECT_HEADERS GRASP_RUNTIME_URL
  [ "${GRASP_BOOTSTRAP_NO_EXEC:-}" = 1 ] && exit 0
  exec "$ROOT/current/scripts/startup.sh"
}

fetch() {
  local url="${GRASP_RUNTIME_URL:-}" attempts="${GRASP_BOOTSTRAP_ATTEMPTS:-5}" attempt version
  [ -n "$url" ] || { log "GRASP_RUNTIME_URL 未设置"; exit 1; }
  unset GRASP_GIT_STAGE
  # The immutable pod template pins the allocation, even on an offline cache hit.
  if [[ -v GRASP_BOOT_ALLOCATION ]]; then
    local key_digest
    key_digest="$(printf '%s' "${GRASP_RUNNER_KEY:-}" | sha256sum | cut -c1-64)"
    [[ -n "${GRASP_RUNNER_KEY:-}" && "$GRASP_BOOT_ALLOCATION" = "$key_digest" ]] || exit 1
  fi
  if [[ "$url" == */resume/* ]] && [ "${GRASP_BOOTSTRAP_FORCE_FETCH:-}" != 1 ] && cached_runtime_valid; then
    log "复用已安装的运行时"
    launch
  fi
  mkdir -p "$ROOT"
  BATCH="$(mktemp -d "$ROOT/.batch.XXXXXX")"
  trap 'rm -rf "$BATCH"' EXIT
  for ((attempt = 1; attempt <= attempts; attempt++)); do
    if boot_batch download; then break; fi
    [ "$attempt" -lt "$attempts" ] || exit 1
    sleep "$((1 << (attempt - 1)))"
  done
  version="$(install_tgz "$BATCH/runtime.tgz" prepare)" || exit $?
  boot_batch activate "$version"
  if [ -f "$BATCH/git.tgz" ]; then export GRASP_GIT_STAGE="$ROOT/.git-input"; fi
  rm -rf "$BATCH"
  trap - EXIT
  log "运行时 ${version:0:12} 已安装"
  launch
}

install_stdin() {
  STDIN_TGZ="$(mktemp)"
  trap 'rm -f "$STDIN_TGZ"' EXIT
  cat >"$STDIN_TGZ"
  install_tgz "$STDIN_TGZ"
}

version() {
  if [ ! -f "$ROOT/current/MANIFEST" ]; then
    log "尚未安装运行时包"
    exit 1
  fi
  manifest_get "$ROOT/current" version
}

case "${1:-}" in
  fetch) fetch ;;
  install-stdin) install_stdin ;;
  version) version ;;
  *)
    echo "usage: grasp-bootstrap.sh <fetch|install-stdin|version>" >&2
    exit 2
    ;;
esac
