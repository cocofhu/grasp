package session

import (
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/cocofhu/grasp/link"
	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
)

func TestSteerReadinessFollowsTurnReceipt(t *testing.T) {
	for _, mode := range []string{"start", "reattach"} {
		t.Run(mode, func(t *testing.T) {
			checkReadiness(t, mode)
		})
	}
}

func checkReadiness(t *testing.T, mode string) {
	gate, seen := make(chan struct{}), make(chan struct{}, 2)
	proceed := sync.OnceFunc(func() { close(gate) })
	var turns, steers atomic.Int32
	b := delayedSteerBridge(t, mode, gate, seen, &turns, &steers)
	defer b.Close()
	defer proceed()
	owner, row := readySourceAt(t, b.Listener.Addr().(*net.TCPAddr).Port)
	peer, _ := newSiblingController(t, owner)
	ch, stop, err := owner.Subscribe(row.ID, row.UserID, -1, "")
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	first, err := owner.QueueTurn(row.ID, row.UserID, conversationopsapi.TurnInput{ClientMessageID: "test-a", Text: "first"})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-seen:
	case <-time.After(7 * time.Second):
		t.Fatal("no receipt request")
	}
	second, err := owner.QueueTurn(row.ID, row.UserID, conversationopsapi.TurnInput{ClientMessageID: "test-b", Text: "second"})
	if err != nil {
		t.Fatal(err)
	}
	var seq = -1
	timeout := time.After(10 * time.Second)
	next := func() turnqueue.Event {
		t.Helper()
		select {
		case ev, ok := <-ch:
			if !ok {
				t.Fatal("subscription closed")
			}
			seq = max(seq, ev.Seq)
			return ev
		case <-timeout:
			t.Fatal("no turn state")
		}
		return turnqueue.Event{}
	}
	checkBeforeReceipt(t, next, mode, first.UserMsgID)
	checkControlSnapshots(t, owner, peer, row.ID, row.UserID, seq, false)
	// Even a stale client must leave the item eligible for delivery after acceptance.
	if out, err := owner.SteerQueued(t.Context(), row.ID, row.UserID, second.UserMsgID); err != nil || out != turnqueue.SteerOutcomeNext || steers.Load() != 0 {
		t.Fatalf("early steer: %v %v", out, err)
	}
	proceed()
	for {
		ev := next()
		if ev.Event == string(ConversationEventPhase) {
			if ev.Payload["userMsgId"] != first.UserMsgID || ev.Payload["steerable"] != true || ev.Payload["phase"] != string(ConversationPhaseRunning) {
				t.Fatalf("after receipt: %+v", ev.Payload)
			}
			break
		}
	}
	checkControlSnapshots(t, owner, peer, row.ID, row.UserID, seq, true)
	outcome, err := peer.SteerQueued(t.Context(), row.ID, row.UserID, second.UserMsgID)
	if err != nil || outcome != turnqueue.SteerOutcomeJoined {
		t.Fatalf("steer after receipt: %s %v", outcome, err)
	}
	waitFor(t, "drain", owner.findQueue(row.ID).Idle)
	if turns.Load() != 1 || steers.Load() != 1 {
		t.Fatalf("%d prompts, %d steers", turns.Load(), steers.Load())
	}
}

func checkBeforeReceipt(t *testing.T, next func() turnqueue.Event, mode, turn string) {
	t.Helper()
	var sawRunning, sawDetach bool
	for {
		ev := next()
		if ev.Event == string(ConversationEventPhase) {
			if ev.Payload["steerable"] == true {
				sawRunning = true
			} else if sawRunning {
				sawDetach = true
			}
		}
		if ev.Event == turnqueue.EventQueueState && ev.Payload["waiting"] == 1 && ev.Payload["userMsgId"] == turn {
			if ev.Payload["phase"] != string(ConversationPhasePreparing) || ev.Payload["steerable"] != false {
				t.Fatalf("waiting for receipt: %+v", ev.Payload)
			}
			break
		}
	}
	if mode == "start" && sawRunning || mode == "reattach" && !sawDetach {
		t.Fatalf("unexpected phases before receipt: running=%t detached=%t", sawRunning, sawDetach)
	}
}

// Delay the first receipt or the receipt replayed after a dropped start.
func delayedSteerBridge(t *testing.T, mode string, gate <-chan struct{}, seen chan<- struct{}, turns, steers *atomic.Int32) *httptest.Server {
	t.Helper()
	original, _ := sandboxtest.ACPServer(t)
	t.Cleanup(original.Close)
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ws" && r.URL.Path != link.TurnStartPath && r.URL.Path != link.TurnObservePath {
			original.Config.Handler.ServeHTTP(w, r)
			return
		}
		up := websocket.Upgrader{}
		c, err := up.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = c.Close() }()
		op := r.URL.Query().Get("operation")
		frame := func(n int, d map[string]any) {
			_ = c.WriteJSON(map[string]any{"op": "event", "opId": op, "turnSeq": n, "data": d})
		}
		done := func(n int) { frame(n, map[string]any{"type": "prompt_done", "stopReason": "end_turn"}) }
		accept := func() {
			m := sandboxtest.TurnSnapshot(r, nil)
			m["capabilities"] = map[string]bool{"steer": true}
			_ = c.WriteJSON(m)
		}
		if r.URL.Path == link.TurnObservePath {
			seen <- struct{}{}
			<-gate
			accept()
		}
		for {
			var m map[string]any
			if c.ReadJSON(&m) != nil {
				return
			}
			switch m["op"] {
			case "connect", "restart_agent":
				_ = c.WriteJSON(map[string]any{"op": "connected", "connectId": m["connectId"], "sessionId": "native", "resumed": false, "capabilities": map[string]bool{"steer": true}})
			case link.TurnStart:
				if turns.Add(1) > 1 {
					accept()
					done(1)
					continue
				}
				if mode == "reattach" {
					accept()
					return
				}
				seen <- struct{}{}
				<-gate
				accept()
			case "steer":
				steers.Add(1)
				frame(1, map[string]any{"type": "user_steer", "steerId": m["steerId"], "opId": op, "text": m["text"]})
				_ = c.WriteJSON(map[string]any{"op": "steer_ack", "turnOpId": op, "steerId": m["steerId"], "status": "delivered"})
				done(2)
			case link.TurnAck:
				m["op"] = link.TurnReleased
				_ = c.WriteJSON(m)
			}
		}
	}))
}

func checkControlSnapshots(t *testing.T, owner, peer *Service, id, user string, seq int, want bool) {
	t.Helper()
	head, cancel, err := owner.Subscribe(id, user, -1, "")
	if err != nil {
		t.Fatal(err)
	}
	snap := <-head
	cancel()
	streamID := snap.Payload["streamId"].(string)
	remote, unsub, err := peer.Subscribe(id, user, seq, streamID)
	if err != nil {
		t.Fatal(err)
	}
	top := <-remote
	unsub()
	if top.Seq != seq || snap.Payload["steerable"] != want || top.Payload["steerable"] != want || top.Payload["phase"] != snap.Payload["phase"] {
		t.Fatalf("cursor=%d, expected readiness %t, owner=%v, peer=%v", seq, want, snap.Frame(), top.Frame())
	}
	for _, svc := range []*Service{owner, peer} {
		view, err := svc.Get(t.Context(), id, user)
		if err != nil || !view.Busy || view.Steerable != want {
			t.Fatalf("invalid turn controls in detail view: %+v (%v)", view, err)
		}
	}
}
