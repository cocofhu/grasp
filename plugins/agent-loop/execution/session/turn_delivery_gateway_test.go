package session

import (
	"net"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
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
	owner, peer := deliveryReplicas(t, 0, nil)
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
	t.Logf("lost ACKs=%d position=%d history=2 tokens=22 prompt=1 model=1 tool=1", a.drop.writes.Load(), gateway.FinalPosition(turn, events))
}
