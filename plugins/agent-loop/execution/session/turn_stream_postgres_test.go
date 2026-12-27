package session

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/link"
	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	"github.com/cocofhu/grasp/plugins/redis"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

const (
	firstChunk = "\u7532"
	sameChunk  = "\u4e59"
	lastChunk  = "\u4e19"
	wholeReply = firstChunk + sameChunk + sameChunk + lastChunk
)

type streamTenant string

func (id streamTenant) TenantID() string { return string(id) }

func streamRedis(t *testing.T, tenant streamTenant) *redis.Service {
	t.Helper()
	addr := os.Getenv("TEST_REDIS_URL")
	if addr == "" {
		t.Skip("set TEST_REDIS_URL to an isolated Redis")
	}
	client, err := redis.New(t.Context(), addr, tenant)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := client.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	return client
}

func streamDB(t *testing.T) *gorm.DB {
	t.Helper()
	cfg := config.DatabaseConfig{Driver: config.DatabaseDriverPostgres, DSN: databasetest.PostgresDSN(t)}
	db, err := databasetest.OpenWithFiles(cfg, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := database.Close(db); err != nil {
			t.Error(err)
		}
	})
	return db
}

func streamReplica(t *testing.T, port int) (*Service, *Service) {
	t.Helper()
	db := streamDB(t)
	owner, _, _, _, _ := conversationFixtureOnDB(t, db, port, 3, nil)
	peer, _ := newSiblingController(t, owner)
	tenant := streamTenant(rand.Text())
	for _, s := range []*Service{owner, peer} {
		cache := streamRedis(t, tenant)
		store := s.runtime.PendingStore().WithWakeups(cache).WithDeltas(cache)
		s.runtime = s.newConversationRuntime(store, turnqueue.NewExecutionRecords(db).Interrupted)
		t.Cleanup(s.StopQueueEdits)
	}
	return owner, peer
}

func streamChatRow(t *testing.T, s *Service, project string) *conversationapi.Session {
	t.Helper()
	view, err := s.Create(t.Context(), "alice", conversationopsapi.CreateInput{AgentName: "agentA", ProjectID: project, RequestID: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	var row *conversationapi.Session
	waitFor(t, "running chat", func() bool {
		row, err = s.Load(view.ID)
		return err == nil && row.Status == sessionstate.Running
	})
	return row
}

func streamSubscribe(t *testing.T, s *Service, row *conversationapi.Session, after int, id string) (<-chan turnqueue.Event, turnqueue.Event) {
	t.Helper()
	ch, stop, err := s.Subscribe(row.ID, row.UserID, after, id)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(stop)
	return ch, <-ch
}

func streamStart(t *testing.T, s *Service, row *conversationapi.Session, text string) string {
	t.Helper()
	receipt, err := s.QueueTurn(row.ID, row.UserID, conversationopsapi.TurnInput{Text: text, ClientMessageID: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	return receipt.UserMsgID
}

type deltaTrace struct {
	position, seq int
	turn          string
	text          []string
	tools         int
}

func (d *deltaTrace) read(t *testing.T, ch <-chan turnqueue.Event, stopAt string) {
	t.Helper()
	deadline := time.After(35 * time.Second)
	for {
		select {
		case ev, ok := <-ch:
			if !ok || ev.Event == turnqueue.EventError {
				t.Fatalf("stream ended early at %+v", d)
			}
			if ev.Event == turnqueue.EventTurnDone {
				if stopAt != "" {
					t.Fatalf("missing %q at %+v", stopAt, d)
				}
				return
			}
			if ev.Type != turnqueue.FrameAcp {
				continue
			}
			if d.add(t, ev) == stopAt && stopAt != "" {
				return
			}
		case <-deadline:
			t.Fatalf("timeout at %+v", d)
		}
	}
}

func (d *deltaTrace) add(t *testing.T, ev turnqueue.Event) string {
	t.Helper()
	var f struct {
		TurnSeq int
		OpID    string
		Data    struct {
			Update struct {
				SessionUpdate string
				Content       json.RawMessage
			}
		}
	}
	if err := json.Unmarshal(ev.Data, &f); err != nil {
		t.Fatal(err)
	}
	wire := ev.Frame()
	if ev.Seq <= d.seq || ev.Position != d.position+1 || f.TurnSeq != ev.Position || f.OpID != gateway.TurnOperation(d.turn) || wire["turnSeq"] != ev.Position || wire["userMsgId"] != d.turn {
		t.Fatalf("unexpected frame after %+v: %+v", d, wire)
	}
	d.seq, d.position = ev.Seq, ev.Position
	u := f.Data.Update
	switch u.SessionUpdate {
	case "agent_message_chunk":
		var content struct{ Text string }
		if err := json.Unmarshal(u.Content, &content); err != nil {
			t.Fatal(err)
		}
		d.text = append(d.text, content.Text)
		return content.Text
	case "tool_call":
		d.tools++
	}
	return ""
}

func assertStreamReply(t *testing.T, s *Service, row *conversationapi.Session, trace deltaTrace, want []string) {
	t.Helper()
	waitFor(t, "queue idle", s.findQueue(row.ID).Idle)
	rows, err := s.Messages(row.ID, row.UserID)
	if err != nil || len(rows) != 2 || rows[1].Content != strings.Join(want, "") || rows[1].TurnID != trace.turn || !slices.Equal(trace.text, want) {
		t.Fatalf("trace=%+v rows=%+v err=%v", trace, rows, err)
	}
	var saved deltaTrace
	saved.turn = trace.turn
	for _, raw := range rows[1].Events {
		var f struct{ TurnSeq int }
		if err := json.Unmarshal(raw, &f); err != nil {
			t.Fatal(err)
		}
		saved.add(t, turnqueue.Event{Type: turnqueue.FrameAcp, Delta: true, Position: f.TurnSeq, Seq: f.TurnSeq, Data: raw, TurnID: trace.turn})
	}
	if !slices.Equal(saved.text, trace.text) || saved.position != trace.position || saved.tools != trace.tools {
		t.Fatalf("saved events=%+v live=%+v", saved, trace)
	}
	t.Logf("positions=1..%d lastWS=%d text=%q tool_calls=%d history=%q", trace.position, trace.seq, trace.text, trace.tools, rows[1].Content)
}

type suffixFixture struct {
	start, observe atomic.Int32
	cut, finish    chan struct{}
}

func (f *suffixFixture) serve(t *testing.T, w http.ResponseWriter, r *http.Request) {
	t.Helper()
	up := websocket.Upgrader{}
	conn, err := up.Upgrade(w, r, nil)
	if err != nil {
		t.Error(err)
		return
	}
	defer func() { _ = conn.Close() }()
	op := r.URL.Query().Get("operation")
	chunk := func(text string) json.RawMessage { return conversationChunk(op, "agent_message_chunk", text) }
	log := sandboxtest.TurnEvents(chunk(firstChunk), chunk(sameChunk), chunk(sameChunk), chunk(lastChunk),
		map[string]any{"op": "event", "opId": op, "data": map[string]any{"type": "session_update", "update": map[string]any{"sessionUpdate": "tool_call", "toolCallId": "one", "title": "count"}}},
		map[string]any{"op": "event", "opId": op, "data": map[string]string{"type": "prompt_done", "stopReason": "end_turn"}})
	if r.URL.Path == link.TurnStartPath {
		f.start.Add(1)
		var msg struct{ Op, OpID string }
		if conn.ReadJSON(&msg) != nil || msg.OpID != op || msg.Op != link.TurnStart {
			t.Error("wrong start")
			return
		}
		_ = conn.WriteJSON(sandboxtest.TurnSnapshot(r, nil))
		_ = conn.WriteJSON(log[0])
		<-f.cut
		return
	}
	if f.observe.Add(1) != 1 || r.URL.Query().Get("after") != "1" {
		t.Errorf("unexpected observe %s", r.URL)
		return
	}
	// No first frame is available. Mix replay, duplicates, live events,
	// and an early terminal event across the snapshot boundary.
	snap := sandboxtest.TurnSnapshot(r, nil)
	snap["eventLog"] = []any{log[2], log[2], log[4], log[1]}
	_ = conn.WriteJSON(snap)
	<-f.finish
	for _, i := range []int{1, 5, 4, 3, 5} {
		_ = conn.WriteJSON(log[i])
	}
}

func TestTurnStreamOrderAndResume(t *testing.T) { exerciseStreamResume(t, false) }

func TestTurnStreamTakeover(t *testing.T) { exerciseStreamResume(t, true) }

func exerciseStreamResume(t *testing.T, transfer bool) {
	origin, _ := sandboxtest.ACPServer(t)
	t.Cleanup(origin.Close)
	f := suffixFixture{cut: make(chan struct{}), finish: make(chan struct{})}
	cut, finish := sync.OnceFunc(func() { close(f.cut) }), sync.OnceFunc(func() { close(f.finish) })
	defer cut()
	defer finish()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == link.TurnStartPath || r.URL.Path == link.TurnObservePath {
			f.serve(t, w, r)
			return
		}
		origin.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	s, peer := streamReplica(t, srv.Listener.Addr().(*net.TCPAddr).Port)
	row := streamChatRow(t, s, testProject(t, s, nil))
	ch, head := streamSubscribe(t, s, row, -1, "")
	d := deltaTrace{turn: streamStart(t, s, row, "same letters")}
	d.read(t, ch, firstChunk)
	tail := d
	tail.text = nil
	owner, reader := s, peer
	if transfer {
		leaveAbandonedHead(t, s, row.ID)
		peer.RestoreQueuedTurns()
		owner, reader = peer, s
	} else {
		cut()
	}
	d.read(t, ch, sameChunk)
	d.read(t, ch, sameChunk)
	other, snapshot := streamSubscribe(t, reader, row, tail.seq, fmt.Sprint(head.Payload["streamId"]))
	if snapshot.Payload["turnSeq"] != 3 {
		t.Fatalf("gap advanced the cursor: %+v", snapshot)
	}
	finish()
	d.read(t, ch, "")
	tail.read(t, other, "")
	assertStreamReply(t, owner, row, d, []string{firstChunk, sameChunk, sameChunk, lastChunk})
	if transfer {
		cut()
		waitFor(t, "retired lease holder", s.findQueue(row.ID).Idle)
	}
	if f.start.Load() != 1 || f.observe.Load() != 1 || d.tools != 1 || tail.tools != 1 || d.position != 6 || tail.position != 6 || !slices.Equal(tail.text, d.text[1:]) {
		t.Fatalf("starts=%d observes=%d owner=%+v peer=%+v", f.start.Load(), f.observe.Load(), d, tail)
	}
}
