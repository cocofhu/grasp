package session

import (
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
)

// After StartTurn completes there are no more client writes on this
// operation except delivery ACKs. Lose them without failing the write.
type lostDelivery struct {
	armed  atomic.Bool
	writes atomic.Int32
}

type dropControls struct {
	net.Conn
	drop *lostDelivery
}

func (c *dropControls) Write(p []byte) (int, error) {
	if c.drop.armed.Load() {
		c.drop.writes.Add(1)
		return len(p), nil
	}
	return c.Conn.Write(p)
}

func TestTurnDeliveryThroughGateways(t *testing.T) {
	a, b := newTurnLab(t), newTurnLab(t)
	installStreamTool(t, a.work)
	a.sessionRelay(t)
	b.sessionRelay(t)
	owner, peer, fg := deliveryEnvironment(t, 0, nil)
	// Keep the provider stub, but read activity through the actual Gateway
	// and Runner binding on either side of the handoff.
	client := gateway.NewPoolClient("local", a.key, a.base, &http.Transport{DialContext: (&net.Dialer{}).DialContext}, nil)
	fg.Activity = func() (gateway.GuestActivity, error) {
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		return client.Activity(ctx, os.Getenv("TEST_TURN_INSTANCE"), a.binding)
	}
	row := streamChatRow(t, owner, testProject(t, owner, nil))
	a.ProjectRuntime, b.ProjectRuntime = owner.env, peer.env
	a.drop, a.usage = &lostDelivery{}, owner.usage
	owner.env, peer.env = a, b
	turn := streamStart(t, owner, row, "finish offline")
	waitFor(t, "original worker binding", func() bool {
		client := a.SessionClient(row.ID)
		return client != nil && client.ChatID() == row.ChatID && client.WorkerGeneration() != ""
	})
	waitFor(t, "original worker dispatch", func() bool { return a.starts.Load() == 1 })
	waitFor(t, "first ACK and worker reminder", func() bool { return a.drop.writes.Load() >= 2 })
	reply, events, err := peer.FinalReply(t.Context(), row.ID, turn)
	if err != nil || reply != "reply:"+turn || gateway.FinalPosition(turn, events) == 0 {
		t.Fatal("ACK before commit", reply, err)
	}
	if state, err := fg.Activity(); err != nil || !state.Model {
		t.Fatalf("unacknowledged Worker activity = %+v, %v", state, err)
	}
	checkPeerCannotPause(t, peer, row.SandboxID)
	leaveAbandonedHead(t, owner, row.ID)
	a.handoff(t)
	peer.RestoreQueuedTurns()
	waitFor(t, "release on new gateway", func() bool {
		q := peer.findQueue(row.ID)
		return q != nil && q.Idle()
	})
	waitFor(t, "first owner exit", owner.findQueue(row.ID).Idle)
	assertFinalStored(t, peer, row.ID, turn, len(events))
	if a.confirmations.Load() != 0 || b.confirmations.Load() != 1 {
		t.Fatal("unexpected confirmed deliveries", a.confirmations.Load(), b.confirmations.Load())
	}
	if a.starts.Load() != 1 || a.observes.Load() != 0 || b.starts.Load() != 0 || b.observes.Load() != 0 {
		t.Fatal("replayed execution during receipt exchange")
	}
	raw, err := os.ReadFile(filepath.Join(a.work, "delivery"))
	if err != nil || string(raw) != "prompt\nmodel\ntool\n" {
		t.Fatalf("unexpected effects %q: %v", raw, err)
	}
	checkBackgroundWriter(t, b.work, fg, peer, row.SandboxID)
	t.Logf("lost ACKs=%d position=%d history=2 tokens=22 prompt=1 model=1 tool=1", a.drop.writes.Load(), gateway.FinalPosition(turn, events))
}

// After delivery there is no longer a queue or prompt to mask a real process.
func checkBackgroundWriter(t *testing.T, work string, fg *sandboxtest.FakeGateway, peer *Service, id uint) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "python3", "-c", `
import os, sys
with open("pending", "w") as f:
    f.write("saved")
    sys.stdin.read()
os.rename("pending", "committed")
`)
	cmd.Dir = work
	in, err := cmd.StdinPipe()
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
	waitFor(t, "pending workspace write", func() bool { _, err := os.Stat(filepath.Join(work, "pending")); return err == nil })
	// Unlike the sandbox, an unprivileged test host shares /proc with
	// unrelated users. Give the provider fixture just this writer's view.
	// Keep the actual Runner probe in an isolated sandbox running as root.
	if os.Geteuid() != 0 {
		cwd := filepath.Join("/proc", strconv.Itoa(cmd.Process.Pid), "cwd")
		fg.Activity = func() (gateway.GuestActivity, error) {
			dir, err := os.Readlink(cwd)
			if os.IsNotExist(err) {
				return gateway.GuestActivity{}, nil
			}
			return gateway.GuestActivity{Background: dir == work}, err
		}
	}
	if state, err := fg.Activity(); err != nil || state != (gateway.GuestActivity{Background: true}) {
		t.Fatalf("writer activity = %+v, %v", state, err)
	}
	sb := peer.sbx.(*SandboxService)
	sb.SetBackupStore(databasetest.S3Bucket(t))
	checkPeerCannotPause(t, peer, id)
	if err := in.Close(); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	result, err := os.ReadFile(filepath.Join(work, "committed"))
	if err != nil || string(result) != "saved" {
		t.Fatal("lost pending write", err)
	}
	if state, err := fg.Activity(); err != nil || state != (gateway.GuestActivity{}) {
		t.Fatalf("idle Worker activity = %+v, %v", state, err)
	}
	// Simulate the provider's archive and read-only mount operations.
	t.Cleanup(fg.Commands.Set(func(_ context.Context, command string, _ io.Reader) ([]byte, error) {
		if strings.Contains(command, "'--stamp'") {
			return []byte(strings.Repeat("a", 64)), nil
		}
		if strings.Contains(command, "'node_modules'") {
			return result, nil
		}
		return nil, nil
	}))
	if err := sb.Stop(t.Context(), id); err != nil {
		t.Fatal("pause after commit", err)
	}
	t.Log("background write: stop=409, cleanup skipped, committed once, idle stop succeeded")
}
