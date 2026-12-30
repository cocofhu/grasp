package projectchat

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Simulate the per-thread child lists of two workers in the same checkout.
func TestWorkerJobsStayInTheirOwnProcessTree(t *testing.T) {
	proc := t.TempDir()
	write := func(path, contents string) {
		t.Helper()
		file := filepath.Join(proc, path)
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	process := func(id int, command, children string) {
		t.Helper()
		write(fmt.Sprintf("%d/cmdline", id), strings.ReplaceAll(command, " ", "\x00"))
		write(fmt.Sprintf("%d/task/%d/children", id, id), children)
	}
	check := func(pid int, want bool) {
		t.Helper()
		if busy, err := workerJobsIn(proc, pid); err != nil || busy != want {
			t.Fatalf("worker %d jobs = %v, %v; want %v", pid, busy, err, want)
		}
	}
	process(10, "backend -chat-worker a", "")
	write("10/task/11/children", "12 13 14 ")
	process(12, "/usr/bin/codex app-server", "15 16 17 18 19")
	process(13, "", "")
	write("13/stat", "13 (exited) Z 10 0 0")
	// PID 14 exited before its command line was read.
	process(15, "/bin/grasp-desktop browser-mcp -- chrome-devtools-mcp", "21")
	process(16, "/opt/blender-mcp/bin/python3 /usr/local/bin/blender-mcp", "")
	process(17, "/bin/grasp-desktop mcp", "")
	process(18, "/bin/backend mcp --stdio", "")
	process(19, "codex-code-mode-host --listen grpc+stdio://", "")
	process(21, "chrome-devtools-mcp", "")
	process(30, "backend -chat-worker b", "31")
	process(31, "opencode serve", "32")
	process(32, "node server.js", "")
	check(10, false)
	check(30, true)
	write("13/stat", "13 (exec) R 10 0 0")
	check(10, true)
	write("13/stat", "13 (exited) Z 10 0 0")

	write("21/task/22/children", "23")
	process(23, "make test", "")
	check(10, true)
	write("21/task/22/children", "")
	check(10, false)

	// An ACP terminal command may be a sibling of the CLI.
	write("10/task/10/children", "24")
	process(24, "bash -c sleep", "")
	check(10, true)
}

func TestWorkerJobsProbeErrors(t *testing.T) {
	proc := t.TempDir()
	thread := filepath.Join(proc, "1/task/1")
	if err := os.MkdirAll(thread, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := workerJobsIn(proc, 1); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing children interface: %v", err)
	}
	if err := os.WriteFile(filepath.Join(thread, "children"), []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := workerJobsIn(proc, 1); err == nil {
		t.Fatal("invalid PID treated as an idle process tree")
	}
}

func TestWorkerHostTransports(t *testing.T) {
	for _, command := range []string{
		"node /opt/codex/bin/codex.js app-server",
		"node /tmp/grasp-cursor-sdk/bridge-0123.mjs",
		"node /usr/bin/pi --mode rpc --session /tmp/session",
		"node /usr/local/bin/dsh --profile acp --patch patch",
		"kimi acp", "traecli -c model=x acp serve", "qodercli --yolo --acp",
		"grok --no-auto-update agent --always-approve stdio",
		"node /bin/chrome-devtools-mcp.js", "grasp-runner mcp --stdio",
	} {
		if !workerHost(strings.Fields(command)) {
			t.Errorf("idle transport counted as job: %q", command)
		}
	}
	for _, command := range []string{
		"node", "node server.js", "codex exec", "opencode run", "pi --mode json",
		"python3 render.py", "grasp-desktop launch", "backend serve", "bash -c codex app-server",
	} {
		if workerHost(strings.Fields(command)) {
			t.Errorf("job counted as idle transport: %q", command)
		}
	}
}

func TestWorkerJobsLiveProcess(t *testing.T) {
	cmd := exec.CommandContext(t.Context(), "python3", "-c", `
import subprocess, sys
p = subprocess.Popen([sys.executable, "-c", "import time; print('running', flush=True); time.sleep(60)"], stdin=subprocess.DEVNULL)
sys.stdin.readline()
p.terminate()
p.wait()
print("stopped", flush=True)
sys.stdin.readline()
`)
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = in.Close()
		if err := cmd.Wait(); err != nil {
			t.Error(err)
		}
	}()
	check := func(stage string, want bool) {
		t.Helper()
		var actual string
		if _, err := fmt.Fscanln(out, &actual); err != nil || actual != stage {
			t.Fatalf("process stage = %q, %v; want %s", actual, err, stage)
		}
		if busy, err := workerJobs(cmd.Process.Pid); err != nil || busy != want {
			t.Fatalf("worker jobs = %v, %v; want %v", busy, err, want)
		}
	}
	check("running", true)
	if _, err := fmt.Fprintln(in); err != nil {
		t.Fatal(err)
	}
	check("stopped", false)
}
