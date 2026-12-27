package session

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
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
	"github.com/cocofhu/grasp/plugins/agent-loop/execution/session/sessiontest"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
	"github.com/cocofhu/grasp/plugins/usage/ledgertest"
)

const fixtureCall = "fixture-1"
const receiptedCall = "sent-2"

func fixtureReceiptBody() string { return strings.Repeat("abcd", 24<<10) }

type actionFixture struct {
	t                     *testing.T
	business              *httptest.Server
	origin                *httptest.Server
	port                  int
	outcome               messageapi.ToolCallStatus
	readOnly              bool
	order                 []string
	receiptedPosts        atomic.Int32
	repeatDelivery        bool
	posts, gets, observes atomic.Int32
	mu                    sync.Mutex
	starts                []string
	disconnect, finish    chan struct{}
}

func newActionFixture(t *testing.T, outcome messageapi.ToolCallStatus, readOnly bool, order ...string) *actionFixture {
	t.Helper()
	f := &actionFixture{t: t, order: order, outcome: outcome, readOnly: readOnly, disconnect: make(chan struct{}), finish: make(chan struct{})}
	f.business = httptest.NewServer(http.HandlerFunc(f.serveBusiness))
	f.origin, _ = sandboxtest.ACPServer(t)
	bridge := httptest.NewServer(http.HandlerFunc(f.serveWorker))
	f.port = bridge.Listener.Addr().(*net.TCPAddr).Port
	t.Cleanup(bridge.Close)
	t.Cleanup(f.origin.Close)
	t.Cleanup(f.business.Close)
	return f
}

// Count every delivery, including repeats. Only the second call returns its
// result immediately. The original call always loses its transport response.
func (f *actionFixture) serveBusiness(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost && r.URL.Path == "/"+receiptedCall {
		f.receiptedPosts.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": receiptedCall, "status": "completed", "rawOutput": map[string]string{"receipt": "sent-827", "body": fixtureReceiptBody()}})
		return
	}
	if r.URL.Path != "/"+fixtureCall {
		f.t.Error("wrong call ID", r.URL.Path)
	}
	if r.Method == http.MethodPost {
		f.posts.Add(1)
		panic(http.ErrAbortHandler)
	}
	f.gets.Add(1)
	if f.outcome == messageapi.ToolCallStatusUnset {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": fixtureCall, "status": f.outcome, "rawOutput": map[string]any{"receipt": "business-73"}})
}

func (f *actionFixture) operations() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.starts)
}

func toolEvent(op string, update any) map[string]any {
	return map[string]any{"op": "event", "opId": op, "data": map[string]any{"type": "session_update", "update": update}}
}

func (f *actionFixture) startEvent(op string) map[string]any {
	u := map[string]any{"sessionUpdate": "tool_call", "toolCallId": fixtureCall, "title": "send_email sensitive-title", "rawInput": "private-argument", "status": "in_progress"}
	if !f.readOnly {
		u["externalAction"] = "send"
	} else {
		u["kind"] = "read"
	}
	return toolEvent(op, u)
}

func (f *actionFixture) serveWorker(w http.ResponseWriter, r *http.Request) {
	op := r.URL.Query().Get("operation")
	if r.URL.Path == link.TurnStartPath {
		f.mu.Lock()
		f.starts = append(f.starts, op)
		f.mu.Unlock()
	}
	if (r.URL.Path != link.TurnStartPath && r.URL.Path != link.TurnObservePath) || op != f.operations()[0] {
		f.origin.Config.Handler.ServeHTTP(w, r)
		return
	}
	if r.Header.Get("X-Grasp-Generation") != "fixture-"+r.URL.Query().Get("chat") {
		f.t.Error("lost original generation")
	}
	observe := int32(0)
	if r.URL.Path == link.TurnObservePath {
		observe = f.observes.Add(1)
		if observe == 1 {
			w.WriteHeader(http.StatusConflict)
			return
		}
	}
	up := websocket.Upgrader{}
	conn, err := up.Upgrade(w, r, nil)
	if err != nil {
		f.t.Error(err)
		return
	}
	defer func() { _ = conn.Close() }()
	switch observe {
	case 0:
		f.deliver(conn, r, op)
	case 2:
		reply := sandboxtest.TurnSnapshot(r, nil)
		reply["op"], reply["generation"] = link.TurnRetired, "empty-worker"
		_ = conn.WriteJSON(reply)
	default:
		select {
		case <-f.finish:
		case <-f.t.Context().Done():
			return
		}
		callID := r.URL.Query().Get("receiptCallId")
		if (observe > 3) != (callID == fixtureCall) || len(r.URL.Query()["receiptCallId"]) > 1 {
			f.t.Error("unexpected lookup", observe, callID)
		}
		events := f.observedEvents(r, op, callID)
		_ = conn.WriteJSON(sandboxtest.TurnSnapshot(r, events))
		if callID == "" {
			f.confirm(conn, r)
		}
	}
}

func (f *actionFixture) observedEvents(r *http.Request, op, callID string) []map[string]any {
	events := f.terminal(op, callID)
	if callID != "" {
		// A receipt lookup searches the retained operation independently of after.
		return events
	}
	after, err := strconv.Atoi(r.URL.Query().Get("after"))
	if err != nil || after < 0 || len(f.order) == 0 && after > len(events) {
		f.t.Error("invalid observation cursor", after, err)
		return nil
	}
	if plugintest.Selected("redis") && databasetest.RedisURL() != "" {
		want := 1
		if len(f.order) > 0 {
			want = 3
		}
		if after != want {
			f.t.Errorf("observed after %d, want %d confirmed events", after, want)
		}
	}
	if len(f.order) == 0 {
		events = events[after:]
	}
	// Mixed calls already return just the two termination events.
	for i, event := range events {
		event["turnSeq"] = after + i + 1
	}
	return events
}

func (f *actionFixture) deliver(conn *websocket.Conn, r *http.Request, op string) {
	var m struct{ Op, OpID string }
	if conn.ReadJSON(&m) != nil || m.Op != link.TurnStart || m.OpID != op {
		f.t.Error("wrong start")
		return
	}
	_ = conn.WriteJSON(sandboxtest.TurnSnapshot(r, nil))
	position := 0
	send := func(event map[string]any) {
		position++
		event["turnSeq"] = position
		if err := conn.WriteJSON(event); err != nil {
			f.t.Error(err)
		}
	}
	if len(f.order) > 0 {
		for _, id := range f.order {
			if id == receiptedCall {
				f.sendWithReceipt(send, op)
			} else {
				f.sendWithoutReceipt(send, op)
			}
		}
	} else {
		f.sendWithoutReceipt(send, op)
	}
	select {
	case <-f.disconnect:
	case <-f.t.Context().Done():
	}
}

func (f *actionFixture) sendWithoutReceipt(send func(map[string]any), op string) {
	if !f.readOnly {
		resp, err := http.Post(f.business.URL+"/"+fixtureCall, "text/plain", nil)
		if err == nil {
			_ = resp.Body.Close()
			f.t.Error("unexpected business response")
		}
	}
	send(f.startEvent(op))
}

func (f *actionFixture) sendWithReceipt(send func(map[string]any), op string) {
	resp, err := http.Post(f.business.URL+"/"+receiptedCall, "text/plain", nil)
	if err != nil {
		f.t.Error(err)
		return
	}
	defer func() { _ = resp.Body.Close() }()
	var receipt map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&receipt); err != nil {
		f.t.Error(err)
		return
	}
	send(toolEvent(op, map[string]any{"sessionUpdate": "tool_call", "toolCallId": receiptedCall, "status": "in_progress", "externalAction": "send", "rawInput": "private-argument"}))
	send(toolEvent(op, receipt))
}

func (f *actionFixture) terminal(op, callID string) []map[string]any {
	events := []map[string]any{
		f.startEvent(op),
		toolEvent(op, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": fixtureCall, "status": "failed"}),
		map[string]any{"op": "event", "opId": op, "data": map[string]any{"type": "error_text", "text": "agent exited"}},
		map[string]any{"op": "event", "opId": op, "data": map[string]any{"type": "prompt_done", "stopReason": "failed"}},
	}
	if len(f.order) > 0 {
		// The worker retained only process termination, never a tool frame.
		events = events[2:]
	}
	if callID == "" {
		return events
	}
	// Another call and another turn must never supply this call's receipt.
	if len(f.order) == 0 {
		for _, pair := range [][2]string{{op, "other"}, {"stale", fixtureCall}} {
			events = append(events, toolEvent(pair[0], map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": pair[1], "status": "completed", "rawOutput": "unrelated"}))
		}
	}
	resp, err := http.Get(f.business.URL + "/" + callID)
	if err != nil {
		f.t.Error(err)
		return events
	}
	defer func() { _ = resp.Body.Close() }()
	var update map[string]any
	if resp.StatusCode == http.StatusOK && json.NewDecoder(resp.Body).Decode(&update) == nil {
		events = append(events, toolEvent(op, update))
	}
	return events
}

func openActionDB(t *testing.T, cfg config.DatabaseConfig) *gorm.DB {
	t.Helper()
	db, err := databasetest.OpenWithFiles(cfg, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(db) })
	return db
}

func actionPeer(t *testing.T, owner *Service, cfg config.DatabaseConfig) *Service {
	t.Helper()
	db := openActionDB(t, cfg)
	original := owner.sbx.(*conversationFixtureResident).SandboxService
	sb := NewSandboxService(sandboxtest.ResidentStores(db), original.Manager(), conversationFixtureAgentCatalog(owner), nil, SandboxOptions{
		MCPEndpoint: func() string { return "http://mcp.local" }, IdleTTL: time.Minute, Max: 1,
		BridgeReady:  func(context.Context, *gateway.Sandbox) error { return nil },
		ModelBinding: sandboxTestModelResolver,
	}, ledgertest.Writer(db))
	stores := sessiontest.Stores(db, owner.repositories)
	stores.Usage = ledgertest.Writer(db)
	cache := plugintest.OpenQueueRedis(t, databasetest.RedisURL(), database.TenantID(db))
	stores.Queues = stores.Queues.WithWakeups(cache).WithDeltas(cache)
	s := Open(stores, sb, owner.agents, nil)
	s.SetProjects(owner.projects, sb)
	t.Cleanup(s.StopQueueEdits)
	return s
}

func actionChat(t *testing.T, s *Service, project string) string {
	t.Helper()
	v, err := s.Create(t.Context(), "alice", conversationopsapi.CreateInput{ProjectID: project, RequestID: uuid.NewString(), AgentName: "agentA"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "ready chat", func() bool {
		row, err := s.Load(v.ID)
		return err == nil && row.Status == sessionstate.Running
	})
	return v.ID
}

func actionEnqueue(t *testing.T, s *Service, key, body string) string {
	t.Helper()
	ack, err := s.QueueTurn(key, "alice", conversationopsapi.TurnInput{ClientMessageID: body, Text: body})
	if err != nil {
		t.Fatal(err)
	}
	return ack.UserMsgID
}
