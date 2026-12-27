package session

import (
	"bytes"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/cocofhu/grasp/link"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
)

// The CLI records its immediate parent. Pin that process and check both
// executable and Chat before any signal can be sent by this test.
func pinTurnWorker(t *testing.T, path, chat string) int {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	fd, err := unix.PidfdOpen(pid, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = unix.Close(fd) })
	proc := filepath.Join("/proc", string(raw))
	exe, err := os.Readlink(filepath.Join(proc, "exe"))
	if err != nil || exe != os.Getenv("TEST_TURN_RUNNER") {
		t.Fatal("unexpected fixture process", exe, err)
	}
	args, err := os.ReadFile(filepath.Join(proc, "cmdline"))
	if err != nil || !bytes.HasSuffix(args, []byte("\x00-chat-worker\x00"+chat+"\x00")) {
		t.Fatal("unexpected worker identity")
	}
	return fd
}

func TestTurnProcessesThroughGateways(t *testing.T) {
	g := newTurnLab(t)
	g.sessionRelay(t)
	installStreamTool(t, g.work)
	// The counter has no operation deduplication. Pause after the first
	// non-idempotent append until the fault has been injected.
	const tool = `#!/usr/bin/python3
import os, sys, time
with open(sys.argv[1],"a") as out: out.write("tool\n")
deadline=time.monotonic()+45
while not os.path.exists("release"):
    if time.monotonic()>=deadline or os.getppid()==1: sys.exit(1)
    time.sleep(0.01)
`
	if err := os.WriteFile(filepath.Join(filepath.Dir(g.work), "fixture-tool"), []byte(tool), 0700); err != nil {
		t.Fatal(err)
	}
	owner, _ := deliveryReplicas(t, 0, nil)
	g.ProjectRuntime = owner.env
	owner.env = g
	project := testProject(t, owner, nil)
	for _, fault := range []string{"gateway", "worker", "runner"} {
		if !t.Run(fault, func(t *testing.T) {
			g.checkTurnProcess(t, owner, project, fault)
		}) {
			return
		}
	}
}

func (g *turnLab) checkTurnProcess(t *testing.T, owner *Service, project, fault string) {
	t.Helper()
	row := streamChatRow(t, owner, project)
	defer func() {
		if c := g.SessionClient(row.ID); c != nil {
			c.Close()
		}
	}()
	counter := filepath.Join(g.work, "neighbor")
	gate := filepath.Join(g.work, "release")
	defer func() { _ = os.Remove(counter); _ = os.Remove(gate) }()
	calls := func() string {
		raw, _ := os.ReadFile(counter)
		return string(raw)
	}
	const one = "prompt\nmodel\ntool\n"
	a := streamStart(t, owner, row, "A")
	waitFor(t, "A bound to Worker", func() bool { return g.SessionClient(row.ID) != nil })
	waitFor(t, "A inside tool", func() bool { return calls() == one })
	first := g.SessionClient(row.ID).WorkerGeneration()
	worker := pinTurnWorker(t, counter+".worker", row.ChatID)
	b := streamStart(t, owner, row, "B")
	if n, active := pendingTurnCount(t, owner, row.ID); n != 2 || active != 1 {
		t.Fatal("wrong queue before failure", n, active)
	}
	before := g.observes.Load()
	stillLive := g.injectTurnFault(t, worker, fault, row.ID, a, first)
	if err := os.WriteFile(gate, nil, 0600); err != nil {
		t.Fatal(err)
	}
	sandboxtest.WaitForWithin(t, "B completed", 20*time.Second, owner.findQueue(row.ID).Idle)
	second := g.SessionClient(row.ID).WorkerGeneration()
	sameBoot := strings.SplitN(first, ".", 2)[0] == strings.SplitN(second, ".", 2)[0]
	if first == "" || second == "" || (first == second) != stillLive || sameBoot != (fault != "runner") ||
		g.observes.Load() <= before || calls() != one+one {
		t.Fatalf("wrong process or delivery count: %q -> %q, effects %q", first, second, calls())
	}
	history, err := owner.Messages(row.ID, "alice")
	want := messageapi.ConversationMessageStatusStopped
	if stillLive {
		want = messageapi.ConversationMessageStatusOK
	}
	if err != nil || len(history) != 4 || history[1].ID != "reply:"+a || history[1].Status != want ||
		!stillLive && history[1].Error == "" ||
		history[3].ID != "reply:"+b || history[3].Status != messageapi.ConversationMessageStatusOK {
		t.Fatal("unexpected transcript", len(history), err)
	}
	if n, _ := pendingTurnCount(t, owner, row.ID); n != 0 {
		t.Fatal("queue did not drain")
	}
	t.Logf("same launch, same boot=%t original worker live=%t A=%s B=ok prompts=2 models=2 tools=2 queue=0", sameBoot, stillLive, want)
}

// Check the original process handle even when a new stream opens.
func (g *turnLab) injectTurnFault(t *testing.T, worker int, fault, id, turn, first string) bool {
	t.Helper()
	switch fault {
	case "gateway":
		g.handoff(t)
	case "worker":
		if err := unix.PidfdSendSignal(worker, unix.SIGKILL, nil, 0); err != nil {
			t.Fatal(err)
		}
	case "runner":
		res, err := http.Post(g.base+"/restart-runner", "text/plain", nil)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != http.StatusAccepted {
			t.Fatal("runner restart rejected")
		}
	}
	stillLive := fault == "gateway"
	if stillLive {
		waitFor(t, "A reattached", func() bool {
			c := g.SessionClient(id)
			return c != nil && c.IsConnected() && c.InFlightOpID() == link.TurnOperation(turn) && c.WorkerGeneration() == first
		})
	}
	timeout := 0
	if !stillLive {
		timeout = 10000
	}
	for {
		n, err := unix.Poll([]unix.PollFd{{Fd: int32(worker), Events: unix.POLLIN}}, timeout)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil || (n == 0) != stillLive {
			t.Fatalf("unexpected worker liveness %d, %v", n, err)
		}
		return stillLive
	}
}
