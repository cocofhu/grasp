package session

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/cocofhu/grasp/link"
	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/storage/blob"
	"github.com/cocofhu/grasp/plugins/usage/api/tokens"
)

type leaseObserver struct {
	started chan context.Context
	release chan struct{}
}

func (c *leaseObserver) ChatWithTimeout(ctx context.Context, _ uint, text string, _ []blob.PromptImage, _ time.Duration, _ *messageapi.ChatExecution, _ func(json.RawMessage)) (*tokens.TokenUsage, tokens.TokenUsageByModel, error) {
	c.started <- ctx
	select {
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	case <-c.release:
		return nil, nil, nil
	}
}

func (*leaseObserver) Cancel(uint) {}

func TestExpiredOwnerEditReleasesLocalWorker(t *testing.T) {
	for _, mode := range []string{"append", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			s, row := readySource(t)
			s.RestoreQueuedTurns()
			chat := &leaseObserver{make(chan context.Context, 4), make(chan struct{})}
			s.SetChatterForTest(chat)
			_, err := s.QueueTurn(row.ID, row.UserID, conversationopsapi.TurnInput{ClientMessageID: "first", Text: "run"})
			if err != nil {
				t.Fatal(err)
			}
			var running context.Context
			select {
			case running = <-chat.started:
			case <-time.After(5 * time.Second):
				t.Fatal("no first turn")
			}
			defer func() { close(chat.release); waitFor(t, "drain", s.findQueue(row.ID).Idle) }()
			leaveAbandonedHead(t, s, row.ID)
			switch mode {
			case "append":
				_, err = s.QueueTurn(row.ID, row.UserID, conversationopsapi.TurnInput{ClientMessageID: "next", Text: "second"})
			case "cancel":
				err = cancelFixtureTurn(t, s, row.ID, row.UserID, fixtureTurnID(t, s, row.ID))
			}
			if err == nil {
				t.Fatal("edit accepted after losing ownership")
			}
			waitFor(t, "idle after fence", s.findQueue(row.ID).Idle)
			if cause := context.Cause(running); !errors.Is(cause, messageapi.ErrExecutionLost) {
				t.Fatalf("observer stopped with %v", cause)
			}
			s.RestoreQueuedTurns()
			if n, _ := pendingTurnCount(t, s, row.ID); n != 0 {
				t.Fatalf("recovery left %d turns", n)
			}
		})
	}
}

func TestReplacedOwnerCannotSendNativeCancel(t *testing.T) {
	original, _ := fakeACPServer(t)
	defer original.Close()
	type frame struct {
		Op, OpID, ConnectID string
		Epoch               int64
	}
	chat, cancelSeen := make(chan frame, 2), make(chan frame, 2)
	mux := http.NewServeMux()
	mux.Handle("/", original.Config.Handler)
	mux.HandleFunc(link.TurnStartPath, func(w http.ResponseWriter, r *http.Request) {
		up := websocket.Upgrader{}
		c, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = c.Close() }()
		for {
			var m frame
			if err := c.ReadJSON(&m); err != nil {
				return
			}
			switch m.Op {
			case "connect", "restart_agent":
				_ = c.WriteJSON(map[string]any{"op": "connected", "connectId": m.ConnectID, "sessionId": "s1", "resumed": false})
			case link.TurnStart:
				_ = c.WriteJSON(sandboxtest.TurnSnapshot(r, nil))
				chat <- m
			case "cancel":
				cancelSeen <- m
				_ = c.WriteJSON(map[string]any{"op": "event", "turnSeq": 1, "opId": m.OpID, "data": map[string]any{"type": "prompt_done", "stopReason": "cancelled"}})
			}
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	s, row := readySourceAt(t, srv.Listener.Addr().(*net.TCPAddr).Port)
	defer func() {
		if c := s.env.SessionClient(row.ID); c != nil {
			c.Close()
		}
	}()
	s.RestoreQueuedTurns()
	_, err := s.QueueTurn(row.ID, row.UserID, conversationopsapi.TurnInput{ClientMessageID: "first", Text: "run"})
	if err != nil {
		t.Fatal(err)
	}
	var op frame
	select {
	case op = <-chat:
	case <-time.After(5 * time.Second):
		t.Fatal("no chat")
	}
	leaveAbandonedHead(t, s, row.ID)
	// The successor owns the operation in the DB, and has not yet
	// opened the resume connection to the bridge.
	claimSuccessor(t, s, row.ID, op.Epoch)
	if err := cancelFixtureTurn(t, s, row.ID, row.UserID, fixtureTurnID(t, s, row.ID)); err == nil {
		t.Fatal("stale cancellation acknowledged")
	}
	waitFor(t, "retired owner", s.findQueue(row.ID).Idle)
	select {
	case got := <-cancelSeen:
		t.Fatalf("retired owner cancelled operation %q at epoch %d", got.OpID, got.Epoch)
	default:
	}
	if n, active := pendingTurnCount(t, s, row.ID); n != 1 || active != 1 {
		t.Fatalf("successor lost its active head: pending=%d active=%d", n, active)
	}
}

func claimSuccessor(t *testing.T, s *Service, id string, previous int64) {
	t.Helper()
	next := turnqueue.NewPendingStore(s.db).Fenced()
	saved, err := next.ReadQueue(t.Context(), id, true)
	if err != nil || len(saved) != 1 {
		t.Fatal("saved queue", err)
	}
	next.Expect(saved)
	var head conversationTurn
	if err := json.Unmarshal(saved[0].Payload, &head); err != nil {
		t.Fatal(err)
	}
	head.Claim = "successor"
	head.ResumeStartedAt, err = s.UnfinishedTurnStart(id, head.ID)
	if err != nil || head.ResumeStartedAt.IsZero() {
		t.Fatal("start", err)
	}
	proposed := saved[0]
	proposed.Payload, err = json.Marshal(head)
	if err != nil {
		t.Fatal(err)
	}
	if err := next.Save(id, []turnqueue.PendingTurn{proposed}); err != nil {
		t.Fatal(err)
	}
	epoch, err := next.ActiveEpoch(t.Context(), id, head.ID, head.Claim)
	if err != nil || epoch <= previous {
		t.Fatal("takeover", epoch, err)
	}
}
