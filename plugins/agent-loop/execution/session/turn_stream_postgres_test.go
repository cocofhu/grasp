package session

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/plugintest"
	"github.com/cocofhu/grasp/link"
	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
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
	owner, _, _, _, _ := openConversationFixture(t, db, port, 3, nil)
	peer, _ := newSiblingController(t, owner)
	tenant := rand.Text()
	for _, s := range []*Service{owner, peer} {
		cache := plugintest.OpenQueueRedis(t, databasetest.RedisURL(), tenant)
		if cache == nil {
			t.Skip("requires the Redis plugin and a dedicated TEST_REDIS_URL or TEST_REDIS_ADDR")
		}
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
	frames        []json.RawMessage
	tools         int
	children      int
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
	d.frames = append(d.frames, ev.Data)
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
	case "subagent_update":
		d.children++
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
	// A child observation between chunks splits the archived text runs
	// without splitting the parent message.
	saved := checkTurnArchive(t, trace.turn, trace.frames, rows[1].Events, trace.position-len(want)+1+trace.children)
	if len(trace.frames) != trace.position || saved.Text() != strings.Join(trace.text, "") || len(saved.Tools()) != trace.tools {
		t.Fatalf("saved text=%q tools=%v live=%+v", saved.Text(), saved.Tools(), trace)
	}
	t.Logf("positions=1..%d lastWS=%d text=%q tool_calls=%d history=%q", trace.position, trace.seq, trace.text, trace.tools, rows[1].Content)
}

type suffixFixture struct {
	start, observe atomic.Int32
	cut, finish    chan struct{}
	text           []string
	cutAt          int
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
	var events []any
	for index, text := range f.text {
		if index == f.cutAt+2 {
			events = append(events, childObservation(op))
		}
		events = append(events, conversationChunk(op, "agent_message_chunk", text))
	}
	events = append(events,
		map[string]any{"op": "event", "opId": op, "data": map[string]any{"type": "session_update", "update": map[string]any{"sessionUpdate": "tool_call", "toolCallId": "one", "title": "count"}}},
		map[string]any{"op": "event", "opId": op, "data": map[string]string{"type": "prompt_done", "stopReason": "end_turn"}})
	log := numberedTurnFrames(t, events)
	if r.URL.Path == link.TurnStartPath {
		f.start.Add(1)
		var msg struct{ Op, OpID string }
		if conn.ReadJSON(&msg) != nil || msg.OpID != op || msg.Op != link.TurnStart {
			t.Error("wrong start")
			return
		}
		_ = conn.WriteJSON(sandboxtest.TurnSnapshot(r, nil))
		for _, frame := range log[:f.cutAt] {
			_ = conn.WriteMessage(websocket.TextMessage, frame)
		}
		<-f.cut
		return
	}
	if f.observe.Add(1) != 1 || r.URL.Query().Get("after") != strconv.Itoa(f.cutAt) {
		t.Errorf("unexpected observe %s", r.URL)
		return
	}
	// No prefix is available. Mix replay, duplicates, live events,
	// and an early terminal event across the snapshot boundary.
	tail := log[f.cutAt:]
	tool, done := tail[len(tail)-2], tail[len(tail)-1]
	snap := sandboxtest.TurnSnapshot(r, nil)
	snap["eventLog"] = []json.RawMessage{tail[1], tail[1], tool, tail[0]}
	_ = conn.WriteJSON(snap)
	<-f.finish
	for _, frame := range []json.RawMessage{tail[0], done, tool} {
		_ = conn.WriteMessage(websocket.TextMessage, frame)
	}
	for _, frame := range tail[2 : len(tail)-2] {
		_ = conn.WriteMessage(websocket.TextMessage, frame)
	}
	_ = conn.WriteMessage(websocket.TextMessage, done)
	sandboxtest.ReleaseTurn(t, conn, r)
}

func TestTurnStreamOrderAndResume(t *testing.T) { exerciseStreamResume(t, false, nil, nil) }

func TestTurnStreamTakeover(t *testing.T) { exerciseStreamResume(t, true, nil, nil) }

func TestTurnStreamLongTakeover(t *testing.T) {
	// Lose the first owner inside a text run and across a Redis read batch.
	var before, after []string
	for i := range 260 {
		before = append(before, fmt.Sprintf("before-%d ", i))
	}
	for i := range 23 {
		after = append(after, fmt.Sprintf(" after-%d", i))
	}
	exerciseStreamResume(t, true, before, after)
}

func exerciseStreamResume(t *testing.T, transfer bool, before, after []string) {
	origin, _ := sandboxtest.ACPServer(t)
	t.Cleanup(origin.Close)
	want := slices.Concat(before, []string{firstChunk, sameChunk, sameChunk, lastChunk}, after)
	f := suffixFixture{cut: make(chan struct{}), finish: make(chan struct{}), text: want, cutAt: len(before) + 1}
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
	position, prefix, err := s.lookup(row.ID).stream.TurnPrefix(t.Context(), d.turn)
	if err != nil || position != f.cutAt || !reflect.DeepEqual(prefix, d.frames) {
		t.Fatalf("prefix at %d, want %d original frames: %v", position, f.cutAt, err)
	}
	tail := deltaTrace{turn: d.turn, seq: d.seq, position: d.position}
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
	if snapshot.Payload["turnSeq"] != f.cutAt+2 {
		t.Fatalf("gap advanced the cursor: %+v", snapshot)
	}
	full, _ := streamSubscribe(t, owner, row, -1, "")
	replay := deltaTrace{turn: d.turn}
	finish()
	d.read(t, ch, "")
	tail.read(t, other, "")
	replay.read(t, full, "")
	if !reflect.DeepEqual(replay.frames, d.frames) {
		t.Fatalf("replay diverged from live stream at takeover after %d", f.cutAt)
	}
	assertStreamReply(t, owner, row, d, want)
	if transfer {
		cut()
		waitFor(t, "retired lease holder", s.findQueue(row.ID).Idle)
	}
	end := len(want) + 3
	if d.children != 1 || tail.children != 1 || replay.children != 1 {
		t.Fatalf("child observation lost or duplicated: live=%d resumed=%d replay=%d", d.children, tail.children, replay.children)
	}
	if f.start.Load() != 1 || f.observe.Load() != 1 || d.tools != 1 || tail.tools != 1 || d.position != end || tail.position != end ||
		!slices.Equal(tail.text, d.text[f.cutAt:]) || !reflect.DeepEqual(tail.frames, d.frames[f.cutAt:]) {
		t.Fatalf("starts=%d observes=%d owner=%+v peer=%+v", f.start.Load(), f.observe.Load(), d, tail)
	}
}
