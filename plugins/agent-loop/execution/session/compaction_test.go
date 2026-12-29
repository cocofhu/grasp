package session

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"

	"github.com/cocofhu/grasp/link"
	"github.com/cocofhu/grasp/plugins/agent-loop/chatcmd"
	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	conversationturn "github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
)

func compactSend(t *testing.T, s *Service, row *conversationapi.Session, text string) string {
	t.Helper()
	ack, err := s.QueueTurn(row.ID, row.UserID, conversationopsapi.TurnInput{ClientMessageID: uuid.NewString(), Text: text})
	if err != nil {
		t.Fatal(err)
	}
	return ack.UserMsgID
}
func compactMarker(t *testing.T, s *Service, row *conversationapi.Session, id string, want conversationturn.CompactionState) conversationturn.Compaction {
	t.Helper()
	messages, err := s.Messages(row.ID, row.UserID)
	if err != nil {
		t.Fatal(err)
	}
	var result conversationturn.Compaction
	for _, m := range messages {
		if m.TurnID == id && m.ID != id {
			t.Fatal("command produced a separate reply")
		}
		if m.ID != id {
			continue
		}
		raw, _ := json.Marshal(m.Events)
		if m.Role != messageapi.ConversationMessageRoleSystem || len(m.Events) == 0 || json.Unmarshal(m.Events[0], &result) != nil || result.OpID != id || strings.Contains(string(raw), "private-summary") {
			t.Fatalf("invalid marker %s", raw)
		}
	}
	if result.State != want {
		t.Fatalf("marker %#v, want %s", result, want)
	}
	return result
}

func TestCompactResetOwnership(t *testing.T) {
	s, row := readySource(t)
	chat := newRestoreChat(false)
	s.SetChatterForTest(chat)
	send := func(text string) string {
		id := compactSend(t, s, row, text)
		waitFor(t, "queue drained", s.findQueue(row.ID).Idle)
		return id
	}
	compactMarker(t, s, row, send("/compact"), conversationturn.CompactSkipped)
	send("first")
	id := send("/compact")
	compactMarker(t, s, row, id, conversationturn.CompactPending)
	next := send("/compact")
	compactMarker(t, s, row, id, conversationturn.CompactSuperseded)
	send("continue")
	compactMarker(t, s, row, next, conversationturn.CompactApplied)
	if got := chat.seen(); len(got) != 2 || !strings.Contains(got[1], "first") {
		t.Fatalf("unexpected prompts %q", got)
	}
	id = send("/compact")
	send("/new")
	compactMarker(t, s, row, id, conversationturn.CompactSuperseded)
	compactMarker(t, s, row, send("/compact"), conversationturn.CompactSkipped)
	if saved, err := s.Load(row.ID); err != nil || saved.ContextResetPending != chatcmd.New {
		t.Fatal("lost pending /new", err)
	}
	send("new thread")
	if got := chat.seen(); len(got) != 3 || strings.Contains(got[2], "first") {
		t.Fatalf("previous context leaked %q", got)
	}
}

type compactFixture struct {
	starts, observes, acks atomic.Int32
	operation              atomic.Value
	gate                   chan struct{}
	takeover               bool
}

func (fixture *compactFixture) server(t *testing.T) *httptest.Server {
	t.Helper()
	origin, _ := sandboxtest.ACPServer(t)
	t.Cleanup(origin.Close)
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if path == link.TurnStartPath && fixture.starts.Add(1) != 2 || path != link.TurnStartPath && path != link.TurnObservePath && path != "/ws" {
			origin.Config.Handler.ServeHTTP(w, r)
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
		switch path {
		case "/ws":
			var connect struct{ ConnectID string }
			if c.ReadJSON(&connect) != nil {
				return
			}
			_ = c.WriteJSON(map[string]any{"op": "connected", "sessionId": "native", "connectId": connect.ConnectID, "resumed": true, "capabilities": map[string]bool{"compact": true}, "compactGeneration": 7})
			_, _, _ = c.ReadMessage()
		case link.TurnStartPath:
			var msg map[string]any
			if c.ReadJSON(&msg) != nil || msg["compactGeneration"] != float64(7) || msg["text"] != nil || msg["opId"] != op || msg["op"] != link.TurnStart {
				t.Errorf("expected a scoped control operation, got %v", msg)
			}
			fixture.operation.Store(op)
		case link.TurnObservePath:
			attempt := fixture.observes.Add(1)
			if fixture.operation.Load() != op {
				t.Error("observed another operation")
				return
			}
			<-fixture.gate
			if fixture.takeover && attempt == 1 {
				return
			}
			events := sandboxtest.TurnEvents(
				map[string]any{"op": "event", "opId": op, "data": map[string]any{
					"type": "session_update", "update": map[string]string{"sessionUpdate": "session_info_update", "title": "private-summary"},
				}},
				map[string]any{"op": "event", "opId": op, "data": map[string]any{
					"type": "context_command", "opId": op, "command": "/compact",
					"compaction": map[string]any{"state": "completed", "trimmed": true, "beforeTokens": 700, "afterTokens": 90, "summary": "private-summary"},
				}},
				map[string]any{"op": "event", "opId": op, "data": map[string]any{
					"type": "prompt_done", "sessionId": "private-summary", "stopReason": "end_turn", "usagePartial": true,
					"usage": map[string]any{"test": map[string]int{"inputTokens": 4, "outputTokens": 7}},
				}},
			)
			if err := c.WriteJSON(sandboxtest.TurnSnapshot(r, events)); err != nil {
				t.Error(err)
				return
			}
			var d link.TurnDelivery
			if c.ReadJSON(&d) != nil || !sandboxtest.ValidDelivery(d, r) || d.Position != len(events) {
				t.Errorf("invalid receipt %#v", d)
				return
			}
			fixture.acks.Add(1)
			d.Op = link.TurnReleased
			_ = c.WriteJSON(d)
		}
	}))
	t.Cleanup(bridge.Close)
	return bridge
}

// The start reaches the worker but its acknowledgement is lost. Keep the FIFO
// until a completed observation has committed the single marker and receipt.
func TestCompactReconnectAndConfirm(t *testing.T) {
	fixture := &compactFixture{gate: make(chan struct{})}
	release := sync.OnceFunc(func() { close(fixture.gate) })
	defer release()
	bridge := fixture.server(t)
	s, row := readySourceAt(t, bridge.Listener.Addr().(*net.TCPAddr).Port)
	compactSend(t, s, row, "first")
	waitFor(t, "first prompt", s.findQueue(row.ID).Idle)
	id := compactSend(t, s, row, "/compact")
	waitFor(t, "observation", func() bool { return fixture.observes.Load() > 0 || s.findQueue(row.ID).Idle() })
	compactMarker(t, s, row, id, conversationturn.CompactRunning)
	if started, err := s.UnfinishedTurnStart(row.ID, id); err != nil || started.IsZero() {
		t.Fatal("missing observer", err)
	}
	if reply, _, err := s.FinalReply(t.Context(), row.ID, id); err != nil || reply != "" {
		t.Fatal("premature receipt", err)
	}
	if st, err := s.SavedTurnStates(t.Context(), row.ID, []string{id}); err != nil || st[id] != conversationapi.TurnRecorded {
		t.Fatal(st, err)
	}
	compactSend(t, s, row, "continue")
	if fixture.starts.Load() != 2 || fixture.operation.Load() != gateway.TurnOperation(id) {
		t.Fatal("FIFO advanced before confirmation")
	}
	release()
	waitFor(t, "confirmed", s.findQueue(row.ID).Idle)
	result := compactMarker(t, s, row, id, conversationturn.CompactCompleted)
	if page, _, err := s.ReadMessagePage(row.ID, row.UserID, "", 20); err != nil || len(page) != 5 || page[2].Usage == nil || page[2].Usage.Total() != 11 {
		t.Fatal("compaction usage missing or duplicated", err)
	}
	if !result.Trimmed || !result.UsagePartial || result.AfterTokens == nil || *result.AfterTokens != 90 || result.BeforeTokens == nil || *result.BeforeTokens != 700 {
		t.Fatalf("lost compaction facts %#v", result)
	}
	if reply, events, err := s.FinalReply(t.Context(), row.ID, id); err != nil || reply != "reply:"+id || gateway.FinalPosition(id, events) != 3 {
		t.Fatal("missing durable receipt", err)
	}
	if saved, err := s.Load(row.ID); err != nil || saved.ContextResetPending != "" || saved.ContextID != row.ContextID || fixture.acks.Load() != 1 || fixture.starts.Load() != 3 {
		t.Fatalf("reset or duplicate operation: %v, %d starts, %d acks", err, fixture.starts.Load(), fixture.acks.Load())
	} else if saved.Title != "first" {
		t.Fatalf("compaction replay changed the title to %q", saved.Title)
	}
}

func TestCompactEvidenceRequiresMatchingCompletion(t *testing.T) {
	op := gateway.TurnOperation("control")
	done := json.RawMessage(`{"op":"event","opId":"` + op + `","turnSeq":2,"data":{"type":"prompt_done"}}`)
	evidence := json.RawMessage(`{"op":"event","opId":"` + op + `","turnSeq":1,"data":{"type":"context_command","command":"/compact","opId":"` + op + `","compaction":{"state":"unsupported"}}}`)
	for _, frames := range [][]json.RawMessage{{evidence}, {done}, {json.RawMessage(strings.ReplaceAll(string(evidence), op, "stale")), done}, {json.RawMessage(strings.Replace(string(evidence), "unsupported", "pending", 1)), done}} {
		if result, _ := compactOutcome("control", frames); result.State != conversationturn.CompactUnknown {
			t.Fatal(result.State)
		}
	}
	if result, _ := compactOutcome("control", []json.RawMessage{evidence, done}); result.State != conversationturn.CompactUnsupported {
		t.Fatal(result.State)
	}
}

func TestCompactTakeoverObservesOriginalOperation(t *testing.T) {
	fixture := &compactFixture{gate: make(chan struct{}), takeover: true}
	release := sync.OnceFunc(func() { close(fixture.gate) })
	defer release()
	bridge := fixture.server(t)
	owner, row := readySourceAt(t, bridge.Listener.Addr().(*net.TCPAddr).Port)
	compactSend(t, owner, row, "first")
	waitFor(t, "first prompt", owner.findQueue(row.ID).Idle)
	id := compactSend(t, owner, row, "/compact")
	waitFor(t, "first observer", func() bool { return fixture.observes.Load() == 1 })
	peer, _ := newSiblingController(t, owner)
	leaveAbandonedHead(t, owner, row.ID)
	peer.RestoreQueuedTurns()
	waitFor(t, "successor observer", func() bool { return fixture.observes.Load() >= 2 })
	release()
	waitFor(t, "peer drains", peer.findQueue(row.ID).Idle)
	waitFor(t, "first owner exits", owner.findQueue(row.ID).Idle)
	compactMarker(t, peer, row, id, conversationturn.CompactCompleted)
	if fixture.operation.Load() != gateway.TurnOperation(id) || fixture.starts.Load() != 2 || fixture.acks.Load() != 1 {
		t.Fatalf("duplicate execution or receipt: %d starts, %d acknowledgements", fixture.starts.Load(), fixture.acks.Load())
	}
}
