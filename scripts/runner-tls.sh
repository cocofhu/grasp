#!/usr/bin/env bash
# Local Docker deployments only. The Runner receives just the public certificate.
set -eu
umask 077
dir="${1:?usage: runner-tls.sh DIR}"
mkdir -p "$dir"
if [[ -s "$dir/tls.crt" && -s "$dir/tls.key" ]]; then
  openssl x509 -in "$dir/tls.crt" -checkend 0 -noout >/dev/null
  exit
fi
if [[ -e "$dir/tls.crt" || -e "$dir/tls.key" ]]; then
  echo "Incomplete Gateway registration TLS identity in $dir" >&2
  exit 1
fi
openssl req -nodes -x509 -newkey rsa:2048 -days 825 -subj '/CN=host.docker.internal' \
  -addext "subjectAltName=DNS:host.docker.internal,IP:${2:-127.0.0.1}" \
  -keyout "$dir/tls.key" -out "$dir/tls.crt"
