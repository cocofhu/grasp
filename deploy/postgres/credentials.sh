#!/usr/bin/env bash
# Generate once. Replacing this file cannot change roles in an existing cluster.
set -euo pipefail
umask 077
target=${1:?usage: bash deploy/postgres/credentials.sh PATH}
if [[ -e "$target" ]]; then
  for key in GRASP_PG_ADMIN_PASSWORD GRASP_PG_SERVER_PASSWORD GRASP_PG_GATEWAY_PASSWORD; do
    if ! grep -q "^${key}=." "$target"; then
      echo "Incomplete PostgreSQL credentials in $target. Restore the original file." >&2
      exit 1
    fi
  done
  exit 0
fi
tmp=$(mktemp "$target.XXXXXX")
trap 'rm -f "$tmp"' EXIT
for key in GRASP_PG_ADMIN_PASSWORD GRASP_PG_SERVER_PASSWORD GRASP_PG_GATEWAY_PASSWORD; do
  password=$(openssl rand -hex 32)
  printf '%s=%s\n' "$key" "$password" >>"$tmp"
done
ln "$tmp" "$target"
