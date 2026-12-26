#!/usr/bin/env bash
# Exercise provider mappings and the real image bootstrap.
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
STARTUP="$ROOT/sandbox/scripts/startup.sh"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

# All provider roots are selected by the initial startup script.
sed -n '/^AGENT_PROVIDER=/,/^export AGENT_PROVIDER CONFIG_ROOT$/p' "$STARTUP" >"$TMP/provider-root.sh"
for provider in cursor:.cursor claude_code:.claude codebuddy:.codebuddy deepseek_harness:.dsh kimi_code:.kimi-code; do
  tool="${provider%%:*}"
  mapped="$(AGENT_PROVIDER="$tool" HOME_DIR=/root bash -c '
    unset CONFIG_ROOT
    source "$1"
    printf "%s %s" "$AGENT_PROVIDER" "${CONFIG_ROOT#"$HOME_DIR"}"
  ' _ "$TMP/provider-root.sh")"
  [ "$mapped" = "$tool /${provider#*:}" ] || { echo "FAIL: $tool in $STARTUP: $mapped" >&2; exit 1; }
done
mapped="$(AGENT_PROVIDER=deepseek_harness HOME_DIR=/root CONFIG_ROOT="$TMP/custom-dsh" bash -c '
  source "$1"
  printf "%s" "$CONFIG_ROOT"
' _ "$TMP/provider-root.sh")"
[ "$mapped" = "$TMP/custom-dsh" ] || { echo "FAIL: dsh config root override" >&2; exit 1; }
echo "OK: provider configuration roots"

python3 -B "$ROOT/scripts/test_bootstrap_batch.py"
