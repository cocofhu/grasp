//go:build linux

package gateway_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/acp"
)

// Open handles while the real tool is blocked. Polling the handles observes
// exit even if the process is a zombie or its numeric PID has been reused.
type chatProcesses struct {
	runnerPID                  int
	runner, worker, cli, stdio int
}

func watchChat(t *testing.T, bin, chat string) chatProcesses {
	t.Helper()
	home := filepath.Join(filepath.Dir(bin), ".grasp", "chats", chat)
	data, err := os.ReadFile(filepath.Join(home, "stdio-pids.json"))
	var pids []int
	if err != nil || json.Unmarshal(data, &pids) != nil || len(pids) != 4 {
		t.Fatal("missing fixture process identities")
	}
	var fds [4]int
	for i, pid := range pids {
		fd, err := unix.PidfdOpen(pid, 0)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = unix.Close(fd) })
		fds[i] = fd
		checkProcess(t, bin, pid, i)
	}
	if _, err := os.Stat(filepath.Join(home, ".grasp", "agent-session.json")); err != nil {
		t.Fatalf("missing session pointer: %v", err)
	}
	checkAgentFiles(t, home)
	return chatProcesses{pids[0], fds[0], fds[1], fds[2], fds[3]}
}

func checkProcess(t *testing.T, bin string, pid, index int) {
	t.Helper()
	dir := fmt.Sprintf("/proc/%d", pid)
	if index != 2 {
		exe, err := os.Readlink(filepath.Join(dir, "exe"))
		if err != nil || exe != filepath.Join(bin, "backend") {
			t.Fatal("unexpected process outside test bundle")
		}
	}
	for _, file := range []string{"cmdline", "environ"} {
		raw, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil || len(raw) == 0 {
			t.Fatalf("cannot inspect live %s", file)
		}
		if bytes.Contains(raw, []byte("synthetic-turn-")) || bytes.Contains(raw, []byte("/mcp/sessions/")) {
			t.Fatalf("platform material in %s", file)
		}
		if index == 3 && file == "cmdline" && string(raw) != filepath.Join(bin, "backend")+"\x00mcp\x00--stdio\x00" {
			t.Fatal("unexpected stdio command")
		}
	}
}

func requireRunning(t *testing.T, fds ...int) {
	t.Helper()
	for _, fd := range fds {
		if n, err := unix.Poll([]unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}, 0); err != nil || n != 0 {
			t.Fatalf("process exited during controller handover: %v", err)
		}
	}
}

func waitExited(t *testing.T, fds ...int) {
	t.Helper()
	for _, fd := range fds {
		entry := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
		for {
			n, err := unix.Poll(entry, 10000)
			if errors.Is(err, unix.EINTR) {
				continue
			}
			if err != nil || n != 1 || entry[0].Revents&unix.POLLIN == 0 {
				t.Fatalf("controlled process did not exit: %v", err)
			}
			break
		}
	}
}

func TestPlatformStdioExit(t *testing.T) {
	for _, mode := range []string{"close", "worker", "runner"} {
		t.Run(mode, func(t *testing.T) { checkStdioExit(t, mode) })
	}
}

func checkStdioExit(t *testing.T, mode string) {
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	sandbox, bin := stdioProject(t)
	f := newDelayedHistory(ctx)
	endpoint, open := historyProject(t, ctx, sandbox, bin, f)
	a, b := open("one"), open("two")
	_, eventA, old := startHistoryTurn(ctx, endpoint, a, "one-cancel", 1)
	waitHistory(t, ctx, f.blocked)
	waitHistory(t, ctx, eventA)
	_, eventB, sibling := startHistoryTurn(ctx, endpoint, b, "two-held", 1)
	waitHistory(t, ctx, f.held)
	waitHistory(t, ctx, eventB)
	one, two := watchChat(t, bin, "one"), watchChat(t, bin, "two")
	if one.runnerPID != two.runnerPID || a.WorkerGeneration() == b.WorkerGeneration() {
		t.Fatal("expected independent Workers on the same Runner")
	}
	checkAgentFiles(t, sandbox.WorkspaceDir)
	switch mode {
	case "close":
		if err := sandbox.CloseChat(ctx, "one"); err != nil {
			t.Fatal(err)
		}
	case "worker":
		killProcess(t, one.worker)
	case "runner":
		killProcess(t, one.runner)
		waitExited(t, one.runner, two.worker, two.cli, two.stdio)
		requireStopped(t, <-sibling)
	}
	waitExited(t, one.worker, one.cli, one.stdio)
	waitHistory(t, ctx, f.cancelled)
	requireStopped(t, <-old)
	if mode == "runner" {
		dir := filepath.Dir(bin)
		sandbox = gateway.LaunchLocalProject(t, filepath.Join(dir, "share/backend"), dir, filepath.Join(bin, "backend"))
		endpoint, open = historyProject(t, ctx, sandbox, bin, f)
	}

	next := open("one")
	if next.WorkerGeneration() == a.WorkerGeneration() {
		t.Fatal("replacement kept the old generation")
	}
	observer := sandbox.ACP().WithChatID("one")
	defer observer.Close()
	stale := gateway.WithWorkerGeneration(ctx, a.WorkerGeneration())
	if result, err := observer.ResumeTurn(gateway.WithExecution(stale, "one-cancel", 2), "one-cancel", nil); result != nil || !errors.Is(err, acp.ErrWorkerLost) || errors.Is(err, acp.ErrResumePending) {
		t.Fatalf("old generation could observe the replacement: %v", err)
	}
	_, _, done := startHistoryTurn(ctx, endpoint, next, "one-last", 1)
	checkHistoryTurn(t, <-done, "one")
	if mode != "runner" {
		close(f.release)
		checkHistoryTurn(t, <-sibling, "two")
		if open("two").WorkerGeneration() != b.WorkerGeneration() {
			t.Fatal("sibling was replaced")
		}
	}
	if f.calls.Load() != 3 {
		t.Fatalf("expected exactly three history calls, got %d", f.calls.Load())
	}
}

func killProcess(t *testing.T, fd int) {
	t.Helper()
	if err := unix.PidfdSendSignal(fd, unix.SIGKILL, nil, 0); err != nil {
		t.Fatal(err)
	}
}

func requireStopped(t *testing.T, out historyOutcome) {
	t.Helper()
	if strings.Contains(out.events, "late result") || strings.Contains(out.events, "synthetic-turn-") || strings.Contains(out.events, "history for ") {
		t.Fatal("old observer received tool data")
	}
	if out.result != nil {
		for _, call := range out.result.ToolCalls {
			if call.Status == message.ToolCallStatusCompleted {
				t.Fatal("old tool completed after shutdown")
			}
		}
		// ACP preserves partial events on a bridge error. In that case
		// the exit reason is in ErrorText and there is no prompt_done.
		if out.result.Interrupted || out.result.Failed ||
			out.result.StopReason == "" && strings.Contains(out.result.ErrorText, "Codex app-server exited") {
			return
		}
	}
	if !errors.Is(out.err, acp.ErrResumePending) {
		t.Fatalf("old observer did not report a stopped turn: %v", out.err)
	}
}

// Only observations follow the second start until the original operation
// has an outcome. A new message must never be needed to unblock it.
func TestPlatformStdioRefreshFailure(t *testing.T) {
	t.Run("recover", func(t *testing.T) { checkStdioRefresh(t, 1, "one-first") })
	t.Run("retire", func(t *testing.T) { checkStdioRefresh(t, 2, "one-unsent") })
}

func checkStdioRefresh(t *testing.T, failures int, op string) {
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	sandbox, bin := stdioProject(t)
	f := newDelayedHistory(ctx)
	endpoint, open := historyProject(t, ctx, sandbox, bin, f)
	a := open("one")
	_, _, first := startHistoryTurn(ctx, endpoint, a, "one-prime", 1)
	checkHistoryTurn(t, <-first, "one")
	a.Close()
	reused := open("one")
	if reused.WorkerGeneration() != a.WorkerGeneration() || reused.SessionID() != a.SessionID() {
		t.Fatal("changed Worker or native conversation before refresh")
	}
	home := filepath.Join(filepath.Dir(bin), ".grasp", "chats", "one")
	if err := os.WriteFile(filepath.Join(home, "fail-opens"), fmt.Append(nil, failures), 0600); err != nil {
		t.Fatal(err)
	}
	close(f.release)
	_, _, second := startHistoryTurn(ctx, endpoint, reused, op, 2)
	start := <-second
	reused.Close()
	for _, epoch := range []int64{2, 3} {
		observer := sandbox.ACP().WithChatID("one")
		run := gateway.WithExecution(gateway.WithWorkerGeneration(ctx, a.WorkerGeneration()), op, epoch)
		var replay strings.Builder
		result, err := observer.ResumeTurn(run, op, func(raw json.RawMessage) { replay.Write(raw) })
		observer.Close()
		if failures == 2 {
			if !errors.Is(start.err, acp.ErrResumePending) || !errors.Is(err, acp.ErrTurnNotAdmitted) || result != nil {
				t.Fatalf("unsettled unsent prompt: start=%v observe=%v", start.err, err)
			}
			continue
		}
		checkHistoryTurn(t, start, "one")
		checkHistoryTurn(t, historyOutcome{result, err, replay.String()}, "one")
		if observer.SessionID() != a.SessionID() || result.SessionReset || result.OpID != gateway.TurnOperation(op) {
			t.Fatal("observer lost the original operation or native session")
		}
	}
	attempts, err := os.ReadFile(filepath.Join(home, "agent-attempts"))
	if err != nil {
		t.Fatal(err)
	}
	if failures == 2 {
		if string(attempts) != "open\nprompt\nopen\nopen\n" || f.calls.Load() != 1 {
			t.Fatalf("retired operation reached the model or tool: CLI=%q history=%d", attempts, f.calls.Load())
		}
		next := open("one")
		if next.SessionID() != a.SessionID() || next.WorkerGeneration() != a.WorkerGeneration() {
			t.Fatal("lost the original conversation after retirement")
		}
		_, _, tail := startHistoryTurn(ctx, endpoint, next, "one-first", 4)
		checkHistoryTurn(t, <-tail, "one")
	} else if string(attempts) != "open\nprompt\nopen\nopen\nprompt\n" {
		t.Fatalf("unexpected CLI activity: %q", attempts)
	}
	if f.calls.Load() != 2 {
		t.Fatalf("expected exactly two history calls, got %d", f.calls.Load())
	}
	select {
	case <-f.held:
	default:
		t.Fatal("second successful operation did not use its own grant")
	}
}

// The wrapper records the Worker and CLI PIDs before exec. Model discovery
// can start a separate short-lived Node process before the first send.
func recordAgentStarts(t *testing.T, env map[string]string, agent string) {
	t.Helper()
	name := "codex"
	if agent == "cursor" {
		name = "node"
	}
	bin, err := exec.LookPath(name)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	script := fmt.Sprintf("#!/bin/sh\necho \"$PPID $$\" >> \"$HOME/agent-pids\"\nexec %q \"$@\"\n", bin)
	if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	env["PATH"] = dir + ":" + os.Getenv("PATH")
}

func watchNativeAgent(t *testing.T, bin, agent string) func() {
	t.Helper()
	path := filepath.Join(filepath.Dir(bin), ".grasp", "chats", agent, "agent-pids")
	initial, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(initial)), "\n")
	var worker, cli int
	if _, err := fmt.Sscan(lines[len(lines)-1], &worker, &cli); err != nil {
		t.Fatal(err)
	}
	var handles []int
	for i, pid := range []int{worker, cli} {
		checkProcess(t, bin, pid, i+1)
		fd, err := unix.PidfdOpen(pid, 0)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = unix.Close(fd) })
		handles = append(handles, fd)
	}
	t.Logf("%s: worker PID %d, CLI PID %d", agent, worker, cli)
	return func() {
		t.Helper()
		requireRunning(t, handles...)
		if after, err := os.ReadFile(path); err != nil || !bytes.Equal(initial, after) {
			t.Fatal("unexpected agent launch between turns")
		}
	}
}
