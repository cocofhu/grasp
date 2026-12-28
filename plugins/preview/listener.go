package preview

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/cocofhu/grasp/kernel/i18n"
	previewmsg "github.com/cocofhu/grasp/plugins/preview/messages"
)

// AttachedListenerError reports a preview listener that still runs inside an
// Agent terminal and so ends with the Agent turn.
type AttachedListenerError struct {
	Port, PID int
	// Cwd and Cmd are shell-quoted; empty when unreadable.
	Cwd, Cmd string
}

func (e *AttachedListenerError) Error() string { return e.Text(i18n.Default) }

// Text renders the error in language l.
func (e *AttachedListenerError) Text(l i18n.Tag) string {
	cwd, cmd := e.Cwd, e.Cmd
	if cwd == "" {
		cwd = i18n.Text(l, previewmsg.WorkdirPlaceholder, nil)
	}
	if cmd == "" {
		cmd = i18n.Text(l, previewmsg.CommandPlaceholder, nil)
	}
	return i18n.Text(l, previewmsg.PreviewAttached, i18n.Args{"Port": e.Port, "PID": e.PID, "Dir": cwd, "Cmd": cmd})
}

// listenerFns defines listeners(), which prints "<local-addr> <pid>" for each
// TCP listener on $port, 127.0.0.1-reachable addresses first. socat forwarders
// to localhost:$port are skipped: E2B's envd binds one on eth0 for every
// loopback listener, often listed before the app itself.
const listenerFns = `
local_addr() {
  local host="${1%:*}"
  host="${host%%\%*}"
  case "${host}" in
    127.*|0.0.0.0|'*'|'[::]'|'[::1]'|'[::ffff:127.'*) return 0 ;;
  esac
  return 1
}

is_forwarder() {
  [ "$(cat "/proc/$1/comm" 2>/dev/null || true)" = socat ] || return 1
  tr '\0' ' ' < "/proc/$1/cmdline" 2>/dev/null | grep -qE "TCP[46]?:(localhost|127\.0\.0\.1):${port}( |$)"
}

listeners() {
  ss -tlnpH 2>/dev/null | awk -v suffix=":${port}" '{
    a = $4
    if (length(a) <= length(suffix) || substr(a, length(a) - length(suffix) + 1) != suffix) next
    pid = ""
    if (match($0, /pid=[0-9]+/)) pid = substr($0, RSTART + 4, RLENGTH - 4)
    print a, pid
  }' | while read -r addr pid; do
    if [ -n "${pid}" ] && is_forwarder "${pid}"; then
      continue
    fi
    if local_addr "${addr}"; then echo "0 ${addr} ${pid}"; else echo "1 ${addr} ${pid}"; fi
  done | sort -s -k1,1 | cut -d' ' -f2-
}
`

// detachedCheck reports whether the app listening on $port survives the end
// of the Agent turn. Agents kill their terminal's session or process tree, so
// the listener is detached only when every ancestor below PID 1 shares its
// session: started via setsid, or orphaned once its launching shell exited.
// It never restarts the listener; the Agent relaunches it (see
// AttachedListenerError).
const detachedCheck = `
field() { ps -o "$1=" -p "$2" 2>/dev/null | tr -d ' ' || true; }

first="$(listeners | head -1)"
if [ -z "${first}" ]; then
  echo "preview: no listener on port ${port}" >&2
  exit 1
fi
pid="${first#* }"
if [ -z "${pid}" ]; then
  echo "preview: cannot see the process listening on port ${port}" >&2
  exit 1
fi

sid="$(field sid "${pid}")"
cur="$(field ppid "${pid}")"
holder=""
for _ in $(seq 1 64); do
  if [ -z "${cur}" ] || [ "${cur}" -le 1 ]; then
    break
  fi
  s="$(field sid "${cur}")"
  if [ -z "${s}" ]; then
    break
  fi
  if [ "${s}" != "${sid}" ]; then
    holder="${cur}"
    break
  fi
  cur="$(field ppid "${cur}")"
done
if [ -z "${holder}" ]; then
  echo "OK pid=${pid}"
  exit 0
fi

echo "ATTACHED pid=${pid}"
cwd="$(readlink -f "/proc/${pid}/cwd" 2>/dev/null || true)"
if [ -n "${cwd}" ]; then
  printf 'CWD %q\n' "${cwd}"
fi
if mapfile -d '' args < "/proc/${pid}/cmdline" 2>/dev/null && [ "${#args[@]}" -gt 0 ]; then
  printf 'CMD'
  printf ' %q' "${args[@]}"
  printf '\n'
fi
`

func listenerScript(port int, body string) string {
	return "set -eu\nport=" + strconv.Itoa(port) + "\n" + listenerFns + body
}

// DetachedListener returns the pid serving port once it no longer depends on
// the Agent's terminal, or *AttachedListenerError while it still does.
func (s *Service) DetachedListener(ctx context.Context, sandboxName string, port int) (int, error) {
	if s.mgr == nil || sandboxName == "" || port <= 0 {
		return 0, nil
	}
	out, err := s.mgr.ExecScript(ctx, sandboxName, 10*time.Second, "bash", listenerScript(port, detachedCheck))
	if err != nil {
		if msg := listenerFailure(out); msg != "" {
			return 0, fmt.Errorf("%s (%w)", msg, err)
		}
		return 0, err
	}
	return parseDetached(out, port)
}

func parseDetached(out string, port int) (int, error) {
	var attached *AttachedListenerError
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "OK pid="):
			if pid := atoiPositive(strings.TrimPrefix(line, "OK pid=")); pid > 0 {
				return pid, nil
			}
		case strings.HasPrefix(line, "ATTACHED pid="):
			attached = &AttachedListenerError{Port: port, PID: atoiPositive(strings.TrimPrefix(line, "ATTACHED pid="))}
		case attached != nil && strings.HasPrefix(line, "CWD "):
			attached.Cwd = strings.TrimPrefix(line, "CWD ")
		case attached != nil && strings.HasPrefix(line, "CMD "):
			attached.Cmd = strings.TrimPrefix(line, "CMD ")
		}
	}
	if attached != nil && attached.PID > 0 {
		return 0, attached
	}
	if msg := lastNonEmptyLine(out); msg != "" {
		return 0, fmt.Errorf("preview: unexpected listener check output: %s", msg)
	}
	return 0, fmt.Errorf("preview: empty listener check output")
}

func atoiPositive(s string) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

// listenerFailure returns the script's own "preview: …" reason; ExecScript
// folds stderr into out, which is otherwise lost behind "exit status 1".
func listenerFailure(out string) string {
	lines := strings.Split(out, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if line := strings.TrimSpace(lines[i]); strings.HasPrefix(line, "preview: ") {
			return line
		}
	}
	return lastNonEmptyLine(out)
}

func lastNonEmptyLine(out string) string {
	lines := strings.Split(out, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if line := strings.TrimSpace(lines[i]); line != "" {
			if len(line) > 200 {
				line = line[:200]
			}
			return line
		}
	}
	return ""
}

// ListenAddrs lists the local addresses (ss "Local Address:Port") holding a
// TCP listener on port inside the sandbox, e.g. "127.0.0.1:3000". Forwarders
// added by the sandbox provider are left out.
func (s *Service) ListenAddrs(ctx context.Context, sandboxName string, port int) ([]string, error) {
	if s.mgr == nil || sandboxName == "" || port <= 0 {
		return nil, fmt.Errorf("sandbox not available")
	}
	script := listenerScript(port, "listeners | cut -d' ' -f1 || true\n")
	out, err := s.mgr.ExecScript(ctx, sandboxName, 5*time.Second, "bash", script)
	if err != nil {
		return nil, err
	}
	return parseListenAddrs(out, port), nil
}

func parseListenAddrs(out string, port int) []string {
	suffix := ":" + strconv.Itoa(port)
	seen := map[string]bool{}
	var addrs []string
	for _, line := range strings.Split(out, "\n") {
		a := strings.TrimSpace(line)
		if a == "" || !strings.HasSuffix(a, suffix) || seen[a] {
			continue
		}
		seen[a] = true
		addrs = append(addrs, a)
	}
	return addrs
}
