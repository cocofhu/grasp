package preview

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
)

func listenerTestService(t *testing.T, name string) (*Service, *sandboxtest.FakeGateway) {
	t.Helper()
	db := newTestDB(t)
	fg := sandboxtest.New(t)
	fg.Seed(name)
	mgr := gateway.NewManager(fg.Client(), gateway.ManagerOptions{Executor: fg.Commands.Run, InstallationID: sandboxtest.InstallationID, WorkspaceDir: "/root/workspace"})
	return New(db, mgr, Options{}), fg
}

func TestParseDetached(t *testing.T) {
	if pid, err := parseDetached("noise\nOK pid=4242\n", 8080); err != nil || pid != 4242 {
		t.Fatalf("pid=%d err=%v", pid, err)
	}
	pid, err := parseDetached("ATTACHED pid=77\nCWD /root/my\\ app\nCMD python3 -m http.server 8080\n", 8080)
	var attached *mcp.AttachedListenerError
	if pid != 0 || !errors.As(err, &attached) {
		t.Fatalf("want attached error, pid=%d err=%v", pid, err)
	}
	if attached.PID != 77 || attached.Port != 8080 || attached.Cwd != `/root/my\ app` || attached.Cmd != "python3 -m http.server 8080" {
		t.Fatalf("attached=%+v", attached)
	}
	msg := err.Error()
	for _, want := range []string{"pid 77", "kill 77;", `(cd /root/my\ app && setsid nohup python3 -m http.server 8080 </dev/null >/tmp/preview-8080.log 2>&1 &)`} {
		if !strings.Contains(msg, want) {
			t.Fatalf("message missing %q: %s", want, msg)
		}
	}
	if _, err := parseDetached("ATTACHED pid=9\n", 3000); err == nil || !strings.Contains(err.Error(), "<启动命令>") || !strings.Contains(err.Error(), "<工作目录>") {
		t.Fatalf("unreadable cmd/cwd must still give a template: %v", err)
	}
	for _, out := range []string{"", "OK pid=abc", "ATTACHED pid=0", "weird"} {
		if _, err := parseDetached(out, 1); err == nil || errors.As(err, &attached) {
			t.Fatalf("%q: want plain error, got %v", out, err)
		}
	}
}

func TestListenerFailure(t *testing.T) {
	cases := map[string]string{
		"": "",
		"noise\npreview: no listener on port 8\n": "preview: no listener on port 8",
		"bash: line 3: ss: command not found\n\n": "bash: line 3: ss: command not found",
	}
	for in, want := range cases {
		if got := listenerFailure(in); got != want {
			t.Fatalf("listenerFailure(%q)=%q want %q", in, got, want)
		}
	}
	if got := lastNonEmptyLine(strings.Repeat("x", 300)); len(got) != 200 {
		t.Fatalf("long line not truncated: %d", len(got))
	}
}

func TestDetachedListenerViaExec(t *testing.T) {
	svc, fg := listenerTestService(t, sandboxtest.LocalID("sb-dl"))
	var sawScript string
	reply, replyErr := "OK pid=7777\n", error(nil)
	restore := fg.Commands.Set(func(_ context.Context, _ string, _ int, _ string, stdin io.Reader) ([]byte, error) {
		b, _ := io.ReadAll(stdin)
		sawScript = string(b)
		return []byte(reply), replyErr
	})
	t.Cleanup(restore)

	pid, err := svc.DetachedListener(context.Background(), sandboxtest.LocalID("sb-dl"), 8080)
	if err != nil || pid != 7777 {
		t.Fatalf("pid=%d err=%v", pid, err)
	}
	if !strings.Contains(sawScript, "port=8080\n") || !strings.Contains(sawScript, "is_forwarder") {
		t.Fatalf("script=%q", sawScript[:min(200, len(sawScript))])
	}
	for _, banned := range []string{"kill ", "setsid"} {
		if strings.Contains(sawScript, banned) {
			t.Fatalf("the check must not restart the listener (%q in script)", banned)
		}
	}

	reply = "ATTACHED pid=12\nCMD node server.js\n"
	var attached *mcp.AttachedListenerError
	if _, err := svc.DetachedListener(context.Background(), sandboxtest.LocalID("sb-dl"), 8080); !errors.As(err, &attached) || attached.PID != 12 {
		t.Fatalf("want attached, got %v", err)
	}

	reply, replyErr = "preview: no listener on port 8080\n", errors.New("Process exited with status 1")
	if _, err := svc.DetachedListener(context.Background(), sandboxtest.LocalID("sb-dl"), 8080); err == nil ||
		!strings.Contains(err.Error(), "no listener on port 8080") || !strings.Contains(err.Error(), "status 1") {
		t.Fatalf("want script reason and exit status, got %v", err)
	}
	reply = ""
	if _, err := svc.DetachedListener(context.Background(), sandboxtest.LocalID("sb-dl"), 8080); err == nil || !strings.Contains(err.Error(), "status 1") {
		t.Fatalf("want exit status, got %v", err)
	}

	if pid, err := (&Service{}).DetachedListener(context.Background(), "sb", 80); pid != 0 || err != nil {
		t.Fatalf("nil manager is a no-op: pid=%d err=%v", pid, err)
	}
}

func TestListenAddrs(t *testing.T) {
	svc, fg := listenerTestService(t, sandboxtest.LocalID("sb-ls"))
	var sawScript string
	restore := fg.Commands.Set(func(_ context.Context, _ string, _ int, _ string, stdin io.Reader) ([]byte, error) {
		b, _ := io.ReadAll(stdin)
		sawScript = string(b)
		return []byte("127.0.0.1:17990\n[::1]:17990\n127.0.0.1:17990\n10.0.0.1:179900\n"), nil
	})
	t.Cleanup(restore)

	addrs, err := svc.ListenAddrs(context.Background(), sandboxtest.LocalID("sb-ls"), 17990)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(addrs, ",") != "127.0.0.1:17990,[::1]:17990" {
		t.Fatalf("addrs=%v", addrs)
	}
	if !strings.Contains(sawScript, "port=17990\n") || !strings.Contains(sawScript, "listeners | cut") {
		t.Fatalf("script=%q", sawScript)
	}
	if _, err := (&Service{}).ListenAddrs(context.Background(), "sb", 1); err == nil {
		t.Fatal("nil manager should error")
	}
}

// The tests below run the in-sandbox scripts against this host's real ss and
// process tree.

func requireTools(t *testing.T, names ...string) {
	t.Helper()
	for _, n := range names {
		if _, err := exec.LookPath(n); err != nil {
			t.Skipf("%s not installed", n)
		}
	}
	if out, err := exec.Command("ss", "-tlnpH").CombinedOutput(); err != nil {
		t.Skipf("ss -tlnpH unusable: %v %s", err, out)
	}
}

func freeTCPPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return p
}

func runListenerScript(t *testing.T, port int, body string) string {
	t.Helper()
	out, err := exec.Command("bash", "-c", listenerScript(port, body)).CombinedOutput()
	if err != nil {
		t.Fatalf("script failed: %v\n%s", err, out)
	}
	return string(out)
}

func waitListening(t *testing.T, port int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if c, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(port), 200*time.Millisecond); err == nil {
			_ = c.Close()
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("nothing listening on %d", port)
}

func listenerPID(t *testing.T, port int) int {
	t.Helper()
	out := runListenerScript(t, port, "listeners | head -1\n")
	f := strings.Fields(out)
	if len(f) != 2 {
		t.Fatalf("listeners=%q", out)
	}
	pid, _ := strconv.Atoi(f[1])
	return pid
}

func killPID(pid int) {
	if pid > 0 {
		_ = syscall.Kill(pid, syscall.SIGKILL)
	}
}

// A server inside a still-open terminal session (the Cursor background
// terminal case) is reported with its command for the Agent to relaunch.
func TestDetachedCheckScriptReportsTerminalChild(t *testing.T) {
	requireTools(t, "ss", "python3")
	port := freeTCPPort(t)
	term := exec.Command("bash", "-c", fmt.Sprintf("python3 -m http.server %d --bind 127.0.0.1 >/dev/null 2>&1", port))
	term.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := term.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = syscall.Kill(-term.Process.Pid, syscall.SIGKILL); _ = term.Wait() })
	waitListening(t, port)

	pid, err := parseDetached(runListenerScript(t, port, detachedCheck), port)
	var attached *mcp.AttachedListenerError
	if pid != 0 || !errors.As(err, &attached) {
		t.Fatalf("terminal child must be attached: pid=%d err=%v", pid, err)
	}
	if !strings.Contains(attached.Cmd, "http.server "+strconv.Itoa(port)) || attached.Cwd == "" {
		t.Fatalf("relaunch hint lost the command: %+v", attached)
	}
}

// `(setsid nohup cmd &)` leaves the server orphaned in its own session.
func TestDetachedCheckScriptAcceptsOrphanedSession(t *testing.T) {
	requireTools(t, "ss", "python3", "setsid")
	port := freeTCPPort(t)
	launch := fmt.Sprintf("(setsid nohup python3 -m http.server %d --bind 127.0.0.1 </dev/null >/dev/null 2>&1 &)", port)
	if out, err := exec.Command("bash", "-c", launch).CombinedOutput(); err != nil {
		t.Fatalf("launch: %v %s", err, out)
	}
	waitListening(t, port)
	server := listenerPID(t, port)
	t.Cleanup(func() { killPID(server) })
	if ppid := procField(t, server, "ppid"); ppid != "1" {
		t.Skipf("orphans reparent to a subreaper (ppid %s) on this host", ppid)
	}

	if pid, err := parseDetached(runListenerScript(t, port, detachedCheck), port); err != nil || pid != server {
		t.Fatalf("pid=%d want %d err=%v", pid, server, err)
	}
}

// E2B's envd forwards each loopback port with socat on eth0; that socat must
// never be taken for the app, even when ss lists it first.
func TestListenerScriptSkipsSocatForwarder(t *testing.T) {
	requireTools(t, "ss", "python3", "socat")
	port := freeTCPPort(t)
	app := exec.Command("python3", "-m", "http.server", strconv.Itoa(port), "--bind", "127.0.0.1")
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { killPID(app.Process.Pid); _ = app.Wait() })
	waitListening(t, port)
	fwd := exec.Command("socat", fmt.Sprintf("TCP4-LISTEN:%d,bind=127.0.0.2,reuseaddr,fork", port), fmt.Sprintf("TCP4:localhost:%d", port))
	if err := fwd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { killPID(fwd.Process.Pid); _ = fwd.Wait() })
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(ssLine(port), "socat") {
		if time.Now().After(deadline) {
			t.Skip("socat did not bind 127.0.0.2")
		}
		time.Sleep(50 * time.Millisecond)
	}

	if got := listenerPID(t, port); got != app.Process.Pid {
		t.Fatalf("listener pid=%d want app %d (ss: %s)", got, app.Process.Pid, ssLine(port))
	}
	if addrs := strings.Fields(runListenerScript(t, port, "listeners | cut -d' ' -f1 || true\n")); strings.Join(addrs, ",") != "127.0.0.1:"+strconv.Itoa(port) {
		t.Fatalf("ListenAddrs must drop the forwarder: %v", addrs)
	}
}

func TestListenerScriptPrefersLoopback(t *testing.T) {
	requireTools(t, "ss")
	out := runListenerScript(t, 1, `
for a in 10.0.0.5:1 '*:1' 127.0.0.1%lo:1 '[::ffff:127.0.0.1]:1' 169.254.0.21:1 '[::1]:1'; do
  if local_addr "$a"; then echo "local $a"; else echo "remote $a"; fi
done
`)
	want := "remote 10.0.0.5:1\nlocal *:1\nlocal 127.0.0.1%lo:1\nlocal [::ffff:127.0.0.1]:1\nremote 169.254.0.21:1\nlocal [::1]:1\n"
	if out != want {
		t.Fatalf("got\n%s\nwant\n%s", out, want)
	}
}

func ssLine(port int) string {
	out, _ := exec.Command("bash", "-c", fmt.Sprintf("ss -tlnpH | grep ':%d '", port)).CombinedOutput()
	return string(out)
}

func procField(t *testing.T, pid int, field string) string {
	t.Helper()
	out, err := exec.Command("ps", "-o", field+"=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		t.Fatalf("ps %s %d: %v", field, pid, err)
	}
	return strings.TrimSpace(string(out))
}
