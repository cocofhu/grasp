#!/bin/bash
set -eu
umask 077
RUN_DIR="${GRASP_RUNTIME_RUN_DIR:-/run/grasp-runtime}"
# Scripts that are not linked into BIN_DIR by the image live next to this one
# in the installed bundle; resolve through the /usr/local/bin symlink.
SCRIPT_DIR="$(dirname "$(readlink -f "${BASH_SOURCE[0]}")")"

pid_alive() { [ -n "${1:-}" ] && kill -0 "$1" 2>/dev/null; }

read_pid() { [ -f "$1" ] && cat "$1" 2>/dev/null; }


# Restarts come from an SSH session: write to the container log and detach.
# GRASP_SERVICES_LOG names a provider's collected log (E2B: bootstrap.log). A
# PID1 whose stdout is /dev/null (E2B init) would silently discard the logs.
service_log_redirect() {
  if [ "${GRASP_SERVICES_INHERIT_STDIO:-}" = "1" ]; then
    return
  fi
  if [ -n "${GRASP_SERVICES_LOG:-}" ] && touch "$GRASP_SERVICES_LOG" 2>/dev/null; then
    exec >>"$GRASP_SERVICES_LOG" 2>&1
  elif [ -w /proc/1/fd/1 ] && [ "$(readlink /proc/1/fd/1 2>/dev/null)" != /dev/null ]; then
    exec >>/proc/1/fd/1 2>>/proc/1/fd/2
  else
    exec >>"$RUN_DIR/services.log" 2>&1
  fi
}

stop_pid() {
  local pid="$1" i
  pid_alive "$pid" || return 0
  kill -TERM "$pid" 2>/dev/null || true
  for i in $(seq 1 100); do
    pid_alive "$pid" || return 0
    sleep 0.1
  done
  kill -KILL "$pid" 2>/dev/null || true
}

MEMCAP_UNIT=grasp-memory-cap

# E2B guests boot systemd: it restarts memory-cap if anything kills it and
# keeps the OOM killer off it. GRASP_SERVICES_SYSTEMD=0/1 forces the choice.
memcap_systemd() {
  case "${GRASP_SERVICES_SYSTEMD:-}" in
    0) return 1 ;;
    1) return 0 ;;
  esac
  [ "$(cat /proc/1/comm 2>/dev/null)" = systemd ] && command -v systemd-run >/dev/null 2>&1
}

# The unit outlives this bundle version: point it at current/, whose old
# version directories are pruned by later runtime updates.
memcap_exec() {
  local current="${GRASP_RUNTIME_ROOT:-/opt/grasp-runtime}/current/scripts/memory-cap.sh"
  if [ "$(readlink -f "$current" 2>/dev/null)" = "$SCRIPT_DIR/memory-cap.sh" ]; then
    echo "$current"
  else
    echo "$SCRIPT_DIR/memory-cap.sh"
  fi
}

start_memory_cap() {
  local pid_file="$RUN_DIR/memory-cap.pid" v
  if [ "${E2B_SANDBOX:-}" != true ]; then
    echo "services: not an E2B VM guest, memory-cap skipped"
    return 0
  fi
  if memcap_systemd; then
    if systemctl is-active --quiet "$MEMCAP_UNIT"; then
      echo "services: memory-cap already running"
      return 0
    fi
    systemctl reset-failed "$MEMCAP_UNIT" >/dev/null 2>&1 || true
    local args=(--unit="$MEMCAP_UNIT" --collect --quiet -p Restart=always -p RestartSec=5
      -p OOMScoreAdjust=-1000 -p Nice=19 -p IOSchedulingClass=idle -E E2B_SANDBOX=true)
    for v in $(compgen -e); do
      case "$v" in GRASP_MEMORY_CAP_*) args+=(-E "$v=${!v}") ;; esac
    done
    if [ -n "${GRASP_SERVICES_LOG:-}" ]; then
      args+=(-p "StandardOutput=append:$GRASP_SERVICES_LOG" -p "StandardError=append:$GRASP_SERVICES_LOG")
    fi
    systemd-run "${args[@]}" "$(memcap_exec)" run || return 1
    echo "services: memory-cap started (systemd unit $MEMCAP_UNIT)"
    return 0
  fi
  if pid_alive "$(read_pid "$pid_file")"; then
    echo "services: memory-cap already running"
    return 0
  fi
  (
    service_log_redirect
    exec setsid "$(memcap_exec)" run </dev/null
  ) &
  echo $! >"$pid_file"
  echo "services: memory-cap started (pid $!)"
}

stop_memory_cap() {
  if memcap_systemd; then
    systemctl stop "$MEMCAP_UNIT" >/dev/null 2>&1 || true
  fi
  stop_pid "$(read_pid "$RUN_DIR/memory-cap.pid")"
  rm -f "$RUN_DIR/memory-cap.pid"
}

status_of() {
  if [ "$1" = memory-cap ] && memcap_systemd; then
    if systemctl is-active --quiet "$MEMCAP_UNIT"; then echo "$1: running"; else echo "$1: stopped"; fi
    return
  fi
  if pid_alive "$(read_pid "$RUN_DIR/$1.pid")"; then
    echo "$1: running"
  else
    echo "$1: stopped"
  fi
}


mkdir -p "$RUN_DIR"
chmod 700 "$RUN_DIR"
[[ $# == 2 && "$2" == memory-cap ]] || exit 2
case "$1" in
  start) start_memory_cap ;;
  stop) stop_memory_cap ;;
  restart) stop_memory_cap; start_memory_cap ;;
  status) status_of memory-cap ;;
  *) exit 2 ;;
esac
