package projectchat

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestWorkspaceJobsBelowCLI(t *testing.T) {
	workspace, runtime := t.TempDir(), t.TempDir()
	for _, tc := range []struct {
		name, args  string
		parent, tty int
	}{
		{"make", "make\x00test", 744, 0},
		{"node", "node\x00task.js", 756, 0},
		{"server", "server", 766, 0},
		{"backend", "backend\x00mcp\x00--stdio", 744, 0},
		{"grasp-desktop", "grasp-desktop\x00mcp", 1, 0},
		{"chrome-devtools", "node\x00/usr/local/bin/chrome-devtools-mcp", 744, 0},
		{"bash", "bash\x00-c\x00make", 1, 7},
		{"node", "node\x00server.js", 1, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			proc := t.TempDir()
			process := func(pid, parent, tty int, name, args, cwd string) {
				t.Helper()
				dir := filepath.Join(proc, fmt.Sprint(pid))
				if err := os.Mkdir(dir, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(cwd, filepath.Join(dir, "cwd")); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "cmdline"), []byte(args), 0600); err != nil {
					t.Fatal(err)
				}
				stat := fmt.Appendf(nil, "%d (%s) S %d 2 3 %d 5", pid, name, parent, tty)
				if err := os.WriteFile(filepath.Join(dir, "stat"), stat, 0600); err != nil {
					t.Fatal(err)
				}
			}
			live := map[int]bool{613: true}
			process(613, 1, 0, "backend", "backend\x00-chat-worker", workspace)
			process(744, 613, 0, "opencode", "opencode", workspace)
			process(756, 744, 0, "grasp-desktop", "grasp-desktop\x00browser-mcp", "/")
			process(766, 756, 0, "chrome-devtools", "node\x00/usr/local/bin/chrome-devtools-mcp", "/")
			process(765, 744, 0, "grasp-desktop", "grasp-desktop\x00mcp", "/")
			process(770, 744, 0, "backend", filepath.Join(runtime, "backend")+"\x00mcp\x00--stdio", runtime)
			if busy, err := activeJobs(proc, workspace, live); err != nil || busy {
				t.Fatalf("idle built-in MCPs kept the workspace busy: %v", err)
			}
			process(777, tc.parent, tc.tty, tc.name, tc.args, workspace)
			if busy, err := activeJobs(proc, workspace, live); err != nil || !busy {
				t.Fatalf("workspace task was missed: %v", err)
			}
			// In a container the runtime can be PID 1 and adopt detached jobs.
			live[1] = true
			if busy, err := activeJobs(proc, workspace, live); err != nil || !busy {
				t.Fatalf("workspace task was missed with the runtime as PID 1: %v", err)
			}
		})
	}
}

func TestRunnerMCPLeavesCheckout(t *testing.T) {
	bin, workspace := t.TempDir(), t.TempDir()
	script, err := os.ReadFile("../../scripts/grasp-runner")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "grasp-runner"), script, 0700); err != nil {
		t.Fatal(err)
	}
	const backend = `#!/bin/sh
set -eu
[ "$0" = "$PWD/backend" ]
[ "$*" = 'mcp --stdio' ]
pwd -P
`
	if err := os.WriteFile(filepath.Join(bin, "backend"), []byte(backend), 0700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), filepath.Join(bin, "grasp-runner"), "mcp", "--stdio")
	cmd.Dir = workspace
	if out, err := cmd.CombinedOutput(); err != nil || string(out) != bin+"\n" {
		t.Fatalf("relay cwd %q: %v", out, err)
	}
}

// Expose only the child under test. A shared host's /proc may include
// unrelated processes whose cwd the test user cannot read.
func TestWorkspaceJobsLiveWriter(t *testing.T) {
	proc, work := t.TempDir(), t.TempDir()
	cmd := exec.CommandContext(t.Context(), "python3", "-c", `
import os, sys
with open("pending", "w") as f:
    f.write("saved")
    print("ready", flush=True)
    sys.stdin.read()
os.rename("pending", "committed")
`)
	cmd.Dir = work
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
		if cmd.ProcessState == nil {
			_ = in.Close()
			_ = cmd.Wait()
		}
	}()
	var ready string
	if _, err := fmt.Fscanln(out, &ready); err != nil || ready != "ready" {
		t.Fatal("writer not ready", err)
	}
	pid := fmt.Sprint(cmd.Process.Pid)
	if err := os.Symlink(filepath.Join("/proc", pid), filepath.Join(proc, pid)); err != nil {
		t.Fatal(err)
	}
	if busy, err := activeJobs(proc, work, nil); err != nil || !busy {
		t.Fatal("live workspace writer missed", err)
	}
	if err := in.Close(); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(work, "committed")); err != nil || string(data) != "saved" {
		t.Fatal("write not committed", err)
	}
	if busy, err := activeJobs(proc, work, nil); err != nil || busy {
		t.Fatal("completed writer retained workspace", err)
	}
}
