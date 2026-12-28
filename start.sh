#!/usr/bin/env bash
# Start a single Docker pool with matching release images.
# Set GRASP_BUILD_LOCAL=1 to build all three from this checkout.
#
# Usage:
#   ./start.sh            foreground
#   ./start.sh -d          detached
#   ./start.sh logs        follow logs
#   ./start.sh down        stop and remove containers
#   ./start.sh restart     down + up -d
#   ./start.sh build       build all three local product images
#   ./start.sh pull        refresh dependencies and product images
#   ./start.sh dev         local source stack (build server/web/gateway)
#   ./start.sh dev -d      local source stack, detached
#   ./start.sh sandbox     build universal-sandbox:local (dev only)
#   ./start.sh gateway     rebuild local sandbox-gateway image (dev only)
#   ./start.sh runtime     rebuild the sandbox runtime bundle (dev only)
#
# Sandbox image build (dev/sandbox): USE_CN_MIRROR defaults to true (Tsinghua).
# If that build fails, start.sh retries once with USE_CN_MIRROR=false.
#
# Requires modern Docker Compose on Linux. Both clients use host networking.
# Each local stack has one PostgreSQL instance with two databases and logins.
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")"
export HOST_REPO_DIR="$(pwd)"

if ! command -v docker >/dev/null 2>&1; then
  echo "error: docker not found" >&2
  exit 1
fi

if ! docker compose version >/dev/null 2>&1; then
  echo "error: docker compose is required" >&2
  exit 1
fi

if [[ ! -f .env ]]; then
  cp .env.example .env
  echo "created .env from .env.example"
fi

set -a
# shellcheck disable=SC1091
source .env
set +a

# Defaults so a bare clone can start without editing .env.
: "${GRASP_PORT:=8080}"
: "${GRASP_DEPLOYMENT_MODE:=local-demo}"
# Both stacks wait for the private Server Redis before starting Grasp.
export GRASP_REDIS_URL="${GRASP_REDIS_URL:-unix:///run/server-redis/redis.sock}"
# Treat image selection as a set. An older Gateway can reject current pool settings.
local_images=0
if [[ -z "${GRASP_IMAGE:-}${SANDBOX_GATEWAY_IMAGE:-}${SANDBOX_IMAGE:-}" ]]; then
  if [[ "${1:-}" == build || "${GRASP_BUILD_LOCAL:-}" == 1 ]]; then
    local_images=1
  else
    release_version=6.0.0-rc.1
    GRASP_IMAGE="ghcr.io/cocofhu/grasp:${release_version}"
    SANDBOX_GATEWAY_IMAGE="ghcr.io/cocofhu/sandbox-gateway:${release_version}"
    SANDBOX_IMAGE="ghcr.io/cocofhu/universal-sandbox:${release_version}"
  fi
fi

# Keep the resource pool identity stable across restarts.
: "${SBGW_RUNNER_PORT:=18443}"
if [[ -z "${GRASP_GATEWAY_SECRET:-}" ]]; then
  GRASP_GATEWAY_SECRET="$(openssl rand -hex 32)"
  chmod 600 .env
  (umask 077; printf '\nGRASP_GATEWAY_SECRET=%s\n' "$GRASP_GATEWAY_SECRET" >>.env)
fi

# Credential encryption key: generated once and kept in .env so saved
# credentials stay readable across restarts.
if [[ -z "${GRASP_SECRETS_KEY:-}" ]]; then
  # shellcheck source=scripts/ensure-secrets-key.sh
  source scripts/ensure-secrets-key.sh
  GRASP_SECRETS_KEY="$(ensure_secrets_key .env)"
fi

if [[ -z "${GRASP_DOCTOR_TOKEN:-}" ]]; then
  GRASP_DOCTOR_TOKEN="$(od -An -N32 -tx1 /dev/urandom | tr -d ' \n')"
fi

export GRASP_DEPLOYMENT_MODE GRASP_IMAGE SANDBOX_GATEWAY_IMAGE
export GRASP_PORT SBGW_RUNNER_PORT GRASP_GATEWAY_SECRET
export SANDBOX_IMAGE GRASP_DOCTOR_TOKEN GRASP_SECRETS_KEY

# Optional stamp for the source stack (`go run` + Dockerfile.dev ldflags).
# Unset / failed rev-parse → empty; overview badge stays hidden (allowed).
if [[ -z "${GIT_COMMIT:-}" ]] && command -v git >/dev/null 2>&1; then
  GIT_COMMIT="$(git -C "$HOST_REPO_DIR" rev-parse HEAD 2>/dev/null || true)"
fi
export GIT_COMMIT="${GIT_COMMIT:-}"

RELEASE_COMPOSE_FILE="${COMPOSE_FILE:-compose.release.yaml}"
DEV_COMPOSE_FILE="docker-compose.yml"
RELEASE_ROOT="${GRASP_LOCALDATA_DIR:-.localdata}"

prepare_databases() {
  local root="$1"
  if [[ -d "$root/postgres" && ! -f "$root/postgres.env" ]]; then
    echo "Restore the PostgreSQL credentials at $root/postgres.env before starting." >&2
    return 1
  fi
  mkdir -p "$root"
  bash deploy/postgres/credentials.sh "$root/postgres.env"
}

run_stack() {
  local file="$1" root="$RELEASE_ROOT"
  shift
  if [[ "$file" == "$DEV_COMPOSE_FILE" ]]; then root=.devdata; fi
  local -a flags=(--env-file .env)
  if [[ -f "$root/postgres.env" ]]; then flags+=(--env-file "$root/postgres.env"); fi
  docker compose "${flags[@]}" -f "$file" "$@"
}

wait_for_url() {
  local url="$1"
  local label="$2"
  local -a probe=()
  if command -v curl >/dev/null 2>&1; then
    probe=(curl -fsS -o /dev/null "$url")
  elif command -v wget >/dev/null 2>&1; then
    probe=(wget -q -O /dev/null "$url")
  else
    echo "${label}: ${url} (no curl/wget; skip probe)"
    return 0
  fi
  echo -n "waiting ${label} ${url} "
  for _ in $(seq 1 60); do
    if "${probe[@]}" >/dev/null 2>&1; then
      echo "ok"
      return 0
    fi
    echo -n "."
    sleep 1
  done
  echo ""
  echo "error: ${label} not ready in 60s; check: ./start.sh logs" >&2
  return 1
}

print_release_endpoints() {
  echo "—— UI/API  http://localhost:${GRASP_PORT}"
  echo "—— health  http://localhost:${GRASP_PORT}/api/health"
  echo "—— first installation: ./start.sh setup-code"
  if ((local_images)); then
    run_stack "$RELEASE_COMPOSE_FILE" -f compose.build.yaml --profile build config --images
  else
    printf '%s\n' "$GRASP_IMAGE" "$SANDBOX_GATEWAY_IMAGE" "$SANDBOX_IMAGE"
  fi
}

check_images() {
  if ((!local_images)) && [[ -z "${GRASP_IMAGE:-}" || -z "${SANDBOX_GATEWAY_IMAGE:-}" || -z "${SANDBOX_IMAGE:-}" ]]; then
    echo "Set GRASP_IMAGE, SANDBOX_GATEWAY_IMAGE and SANDBOX_IMAGE together, or leave all three unset to use the default image set." >&2
    return 1
  fi
}

build_product_images() {
  run_stack "$RELEASE_COMPOSE_FILE" -f compose.build.yaml --profile build build "$@" grasp gateway sandbox
}

# Sandbox runtime images are NOT compose services — compose pull never fetches them.
# Used only by `./start.sh pull`; default up/-d/restart leave the runtime to
# on-demand gateway pull.
ensure_sandbox_runtime_image() {
  local img="${SANDBOX_IMAGE}"
  [[ -n "$img" ]] || return 0
  echo "pulling sandbox runtime image ${img} (GHCR, several GB)..."
  docker pull "$img"
}

# Grasp + Gateway publish images: pull only when missing locally (g1.2).
# Does not refresh tags that are already present; use `./start.sh pull` for that.
ensure_compose_images_if_missing() {
  local images=("${GRASP_IMAGE}" "${SANDBOX_GATEWAY_IMAGE}")
  local -A seen=()
  local img
  for img in "${images[@]}"; do
    [[ -n "$img" ]] || continue
    [[ -n "${seen[$img]:-}" ]] && continue
    seen[$img]=1
    if docker image inspect "$img" >/dev/null 2>&1; then
      echo "compose image present: ${img}"
      continue
    fi
    echo "pulling missing compose image ${img}..."
    docker pull "$img"
  done
}

# shellcheck source=scripts/local-storage.sh
source scripts/local-storage.sh
enable_local_storage_profile

up_release() {
  check_images
  prepare_databases "$RELEASE_ROOT"
  prepare_local_storage "$RELEASE_ROOT"
  local detach="${1:-}"
  bash scripts/runner-tls.sh "$RELEASE_ROOT/runner-tls"
  if ((local_images)); then
    build_product_images
  else
    ensure_compose_images_if_missing
  fi
  if [[ "$detach" == "1" ]]; then
    run_stack "$RELEASE_COMPOSE_FILE" up -d --wait
    wait_for_url "http://127.0.0.1:${GRASP_PORT}/api/health" "api"
    echo "started"
    print_release_endpoints
    echo "data directory: $RELEASE_ROOT (keep postgres.env with the database)"
    echo "logs: ./start.sh logs   stop: ./start.sh down"
  else
    echo "starting (foreground) — UI http://localhost:${GRASP_PORT}"
    run_stack "$RELEASE_COMPOSE_FILE" up
  fi
}

docker_build_sandbox_image() {
  local sandbox_image="$1"
  local gateway_dir="$2"
  local cn_mirror="$3"
  local providers="$4"
  docker build --network=host \
    -t "$sandbox_image" \
    --build-arg AGENT_PROVIDERS="$providers" \
    --build-arg USE_CN_MIRROR="$cn_mirror" \
    -f "${gateway_dir}/sandbox/Dockerfile" \
    "${gateway_dir}/sandbox"
}

build_dev_sandbox_image() {
  local sandbox_image="${GRASP_GATEWAY_SANDBOX_IMAGE:-universal-sandbox:local}"
  local gateway_dir="${SANDBOX_GATEWAY_DIR:-./sandbox-gateway}"
  local cn_mirror="${USE_CN_MIRROR:-true}"
  local providers="${AGENT_PROVIDERS:-all}"
  if [[ ! -f "${gateway_dir}/sandbox/Dockerfile" ]]; then
    echo "error: missing ${gateway_dir}/sandbox/Dockerfile (needed to build ${sandbox_image})" >&2
    exit 1
  fi
  echo "building local sandbox image ${sandbox_image} (USE_CN_MIRROR=${cn_mirror}; first run is slow)..."
  if docker_build_sandbox_image "$sandbox_image" "$gateway_dir" "$cn_mirror" "$providers"; then
    return 0
  fi
  if [[ "$cn_mirror" == "true" ]]; then
    echo "warning: CN mirror build failed; retrying with USE_CN_MIRROR=false" >&2
    docker_build_sandbox_image "$sandbox_image" "$gateway_dir" "false" "$providers"
  else
    echo "error: failed to build ${sandbox_image}" >&2
    exit 1
  fi
}

ensure_dev_sandbox_image() {
  local sandbox_image="${GRASP_GATEWAY_SANDBOX_IMAGE:-universal-sandbox:local}"
  if docker image inspect "$sandbox_image" >/dev/null 2>&1; then
    return 0
  fi
  build_dev_sandbox_image
}

# Sandbox runtime bundle (backend, desktop, startup scripts) the dev
# server hands to sandboxes. Uses host Go when present, else a golang container.
build_dev_runtime() {
  local out=".devdata/sandbox-runtime"
  mkdir -p "$out"
  if command -v go >/dev/null 2>&1; then
    scripts/build-sandbox-runtime.sh "$out" >/dev/null
  else
    docker run --rm --network=host \
      -e GOPROXY="${GOPROXY:-https://goproxy.cn,direct}" -e GOSUMDB="${GOSUMDB:-sum.golang.google.cn}" \
      -v "$HOST_REPO_DIR:/src" -v grasp-runtime-go-mod:/go/pkg/mod -w /src \
      golang:1.26-bookworm scripts/build-sandbox-runtime.sh "$out" >/dev/null
  fi
  echo "sandbox runtime bundle: ${out}/sandbox-runtime.tgz"
}

up_dev() {
  prepare_databases .devdata
  prepare_local_storage .devdata
  local detach="${1:-}"
  if [[ ! -f deploy/grasp/config.yaml ]]; then
    cp deploy/grasp/config.example.yaml deploy/grasp/config.yaml
    echo "created deploy/grasp/config.yaml from deploy/grasp/config.example.yaml"
  fi
  mkdir -p .devdata/sandbox-home
  bash scripts/runner-tls.sh .devdata/runner-tls
  build_dev_runtime
  ensure_dev_sandbox_image
  if [[ "$detach" == "1" ]]; then
    run_stack "$DEV_COMPOSE_FILE" up --build -d --wait
    wait_for_url "http://127.0.0.1:${GRASP_PORT}/api/health" "api"
    echo "started (dev/source)"
    echo "—— API http://localhost:${GRASP_PORT}/api/health  UI http://localhost:5173"
    echo "—— first installation: ./start.sh dev setup-code"
  else
    echo "starting dev stack (foreground) — UI http://localhost:5173"
    run_stack "$DEV_COMPOSE_FILE" up --build
  fi
}

cmd="${1:-up}"
shift || true
case "$cmd" in
  up)
    up_release 0
    ;;
  -d|up-d|detach)
    up_release 1
    ;;
  pull)
    check_images
    if ((local_images)); then
      run_stack "$RELEASE_COMPOSE_FILE" -f compose.build.yaml pull --ignore-buildable
      build_product_images --pull
    else
      run_stack "$RELEASE_COMPOSE_FILE" pull
      ensure_sandbox_runtime_image
    fi
    ;;
  logs)
    if run_stack "$RELEASE_COMPOSE_FILE" ps -q 2>/dev/null | grep -q .; then
      run_stack "$RELEASE_COMPOSE_FILE" logs -f "$@"
    else
      run_stack "$DEV_COMPOSE_FILE" logs -f "$@"
    fi
    ;;
  gw-logs)
    if run_stack "$RELEASE_COMPOSE_FILE" ps -q 2>/dev/null | grep -q .; then
      run_stack "$RELEASE_COMPOSE_FILE" logs -f gateway
    else
      run_stack "$DEV_COMPOSE_FILE" logs -f gateway
    fi
    ;;
  down)
    run_stack "$RELEASE_COMPOSE_FILE" down --remove-orphans || true
    run_stack "$DEV_COMPOSE_FILE" down --remove-orphans || true
    ;;
  setup-code)
    run_stack "$RELEASE_COMPOSE_FILE" exec -T grasp /app/grasp-server setup-code
    ;;
  restart)
    check_images
    prepare_databases "$RELEASE_ROOT"
    run_stack "$RELEASE_COMPOSE_FILE" down --remove-orphans || true
    up_release 1
    ;;
  dev)
    sub="${1:-up}"
    case "$sub" in
      -d|up-d|detach) up_dev 1 ;;
      up|"") up_dev 0 ;;
      setup-code) run_stack "$DEV_COMPOSE_FILE" exec -T server go run ./cmd/grasp setup-code ;;
      *)
        echo "usage: ./start.sh dev [-d|setup-code]" >&2
        exit 1
        ;;
    esac
    ;;
  sandbox)
    sandbox_image="${GRASP_GATEWAY_SANDBOX_IMAGE:-universal-sandbox:local}"
    build_dev_sandbox_image
    echo "built ${sandbox_image}"
    ;;
  gateway)
    run_stack "$DEV_COMPOSE_FILE" build gateway
    ;;
  runtime)
    # Rebuild the runtime bundle only; the dev server reloads it within ~30s
    # and pushes it to running sandboxes on their next use.
    build_dev_runtime
    ;;
  build)
    if ((!local_images)); then
      echo "Unset all three prebuilt image references to build locally." >&2
      exit 1
    fi
    build_product_images
    ;;
  *)
    echo "unknown: $cmd" >&2
    echo "usage: ./start.sh [up|-d|build|pull|logs|gw-logs|down|restart|setup-code|dev|sandbox|gateway|runtime]" >&2
    exit 1
    ;;
esac
