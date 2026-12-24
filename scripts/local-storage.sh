#!/usr/bin/env bash
# Local Compose bootstrap only. Controllers receive read-only keys and S3
# settings from their deployment and never create credentials on disk.
enable_local_storage_profile() {
  if [[ -z "${GRASP_STORAGE_S3_BUCKET:-}" && ",${COMPOSE_PROFILES:-}," != *,local-s3,* ]]; then
    export COMPOSE_PROFILES="${COMPOSE_PROFILES:+$COMPOSE_PROFILES,}local-s3"
  fi
}

prepare_local_storage() {
  local root="$1" key
  local secrets="$root/secrets"
  mkdir -p "$secrets"
  chmod 700 "$secrets"
  for key in sandbox gateway; do
    if [[ ! -e "$secrets/$key" ]]; then
      ssh-keygen -q -t ed25519 -N '' -f "$secrets/$key"
    fi
  done
  if [[ -z "${GRASP_STORAGE_S3_BUCKET:-}" ]]; then
    if [[ -n "${GRASP_STORAGE_S3_ENDPOINT:-}${GRASP_STORAGE_S3_ACCESS_KEY_ID:-}${GRASP_STORAGE_S3_SECRET_ACCESS_KEY:-}" ]]; then
      echo "Set GRASP_STORAGE_S3_BUCKET with external S3 credentials" >&2
      return 1
    fi
    if [[ ! -e "$secrets/object-store" ]]; then
      (umask 077; openssl rand -hex 24 > "$secrets/object-store")
    fi
    GRASP_LOCAL_S3_SECRET="$(<"$secrets/object-store")"
    export GRASP_LOCAL_S3_SECRET
    enable_local_storage_profile
    export GRASP_STORAGE_S3_ENDPOINT="http://127.0.0.1:${GRASP_LOCAL_S3_PORT:-19000}"
    export GRASP_STORAGE_S3_ACCESS_KEY_ID=grasp
    export GRASP_STORAGE_S3_SECRET_ACCESS_KEY="$GRASP_LOCAL_S3_SECRET"
    export GRASP_STORAGE_S3_PATH_STYLE=true GRASP_STORAGE_S3_BUCKET=grasp
  fi
}
