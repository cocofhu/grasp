#!/usr/bin/env bash
# Exercise the actual provider loop with no network, system marker or host CLI.
set -euo pipefail
script="$(dirname "$0")/../sandbox/scripts/install-agent.sh"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
for tool in sh tr rm mktemp; do ln -s "$(command -v "$tool")" "$tmp/$tool"; done
cat >"$tmp/curl" <<'CURL'
#!/bin/bash
[[ "$CASE" != download ]] || exit 28
cat_script='
  [ "$*" = "--release 0.221.0 --no-auto-update" ] || exit 1
  echo install >>"$LOG"
  [ "$CASE" != metadata ] || exit 28
  if [ "$CASE" = transient ] && [ ! -e "$LOG.once" ]; then
    : >"$LOG.once"
    exit 28
  fi'
printf '%s\n' "$cat_script" >"${!#}"
CURL
cat >"$tmp/cli" <<'CLI'
#!/bin/bash
echo "$*" >>"$LOG"
case "$*" in
  --version) [[ "$CASE" != version ]] ;;
  '-c model="auto" acp serve --help') [[ "$CASE" != acp ]] ;;
  *) exit 1 ;;
esac
CLI
printf '%s\n' '#!/bin/bash' '[[ "$1" = /etc/grasp-trae-acp-v2 ]] && echo marker >>"$LOG"' >"$tmp/touch"
printf '%s\n' '#!/bin/sh' 'exit 0' >"$tmp/sleep"
chmod +x "$tmp"/{cli,curl,touch,sleep}
for scenario in missing download metadata version acp transient success; do
  if [[ "$scenario" == download ]]; then ln -s cli "$tmp/traecli"; fi
  for optional in '' trae; do
    log="$tmp/$scenario-$optional"
    : >"$log"
    status=0
    env -i PATH="$tmp" LOG="$log" CASE="$scenario" AGENT_OPTIONAL_PROVIDERS="$optional" \
      /bin/bash "$script" trae >"$log.out" 2>&1 || status=$?
    case "$scenario" in
      transient|success)
        [[ $status == 0 ]]
        [[ $(tail -3 "$log") == $'--version\n-c model="auto" acp serve --help\nmarker' ]]
        ;;
      *)
        if [[ -n "$optional" ]]; then [[ $status == 0 ]]; else [[ $status != 0 ]]; fi
        if grep -qx marker "$log"; then echo "unexpected marker for $scenario" >&2; exit 1; fi
        ;;
    esac
  done
  echo "ok - Trae installer $scenario (required and optional)"
done
