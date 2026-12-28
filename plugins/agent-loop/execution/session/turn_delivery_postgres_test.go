package session

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/plugintest"
	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/link"
	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
	ledgerapi "github.com/cocofhu/grasp/plugins/usage/api"
	"github.com/cocofhu/grasp/plugins/usage/api/queries"
)

// Both replicas use their own pool and the same private schema, bucket and
// Redis namespace. No subscription, history poll or browser drives delivery.
func deliveryReplicas(t *testing.T, port int, configure func(*gorm.DB)) (*Service, *Service) {
	t.Helper()
	owner, peer, _ := deliveryEnvironment(t, port, configure)
	return owner, peer
}

func deliveryEnvironment(t *testing.T, port int, configure func(*gorm.DB)) (*Service, *Service, *sandboxtest.FakeGateway) {
	t.Helper()
	t.Setenv("GRASP_TEST_S3", databasetest.S3Server(t).Endpoint)
	cfg := config.DatabaseConfig{Driver: config.DatabaseDriverPostgres, DSN: databasetest.PostgresDSN(t)}
	db := openActionDB(t, cfg)
	cache := plugintest.OpenQueueRedis(t, databasetest.RedisURL(), database.TenantID(db))
	if cache == nil {
		t.Skip("requires the Redis plugin and a dedicated Redis instance")
	}
	if configure != nil {
		configure(db)
	}
	s, _, fg, _, _ := openConversationFixture(t, db, port, 2, nil)
	store := s.runtime.PendingStore().WithWakeups(cache).WithDeltas(cache)
	s.runtime = s.newConversationRuntime(store, turnqueue.NewExecutionRecords(db).Interrupted)
	t.Cleanup(s.StopQueueEdits)
	return s, actionPeer(t, s, cfg), fg
}

func checkPeerCannotPause(t *testing.T, peer *Service, id uint) {
	t.Helper()
	sb := peer.sbx.(*SandboxService)
	if result, err := sb.CleanupIdle(t.Context(), "alice"); err != nil || result != (sandboxapi.CleanupResult{Skipped: 1}) {
		t.Fatalf("peer cleanup = %+v, %v", result, err)
	}
	var conflict *apperr.Error
	if err := sb.Stop(t.Context(), id); !errors.As(err, &conflict) || conflict.Status != http.StatusConflict || !errors.Is(err, sandboxapi.ErrWorkspaceBusy) {
		t.Fatalf("peer stop = %v", err)
	}
	if row, err := sb.Get(id); err != nil || row.Status != sandboxstate.SandboxStatusRunning || len(row.RecoveryPoints) != 0 {
		t.Fatal("peer released a busy workspace", err)
	}
}

type deliveryWorker struct {
	t              *testing.T
	starts, checks atomic.Int32
	acks           chan link.TurnDelivery
	discard        chan struct{}
	takeover       bool
}

func (f *deliveryWorker) serve(w http.ResponseWriter, r *http.Request) {
	up := websocket.Upgrader{}
	c, err := up.Upgrade(w, r, nil)
	if err != nil {
		f.t.Error(err)
		return
	}
	defer func() { _ = c.Close() }()
	_ = c.SetReadDeadline(time.Now().Add(25 * time.Second))
	if r.URL.Path == link.TurnStartPath {
		if !f.complete(c, r) {
			return
		}
		// Hold the first ACK until the peer has checked the committed reply.
		select {
		case <-f.discard:
		case <-f.t.Context().Done():
			return
		}
		if f.takeover {
			return
		}
	} else {
		q := r.URL.Query()
		if f.checks.Add(1) != 1 || q.Get("final") != "1" || q.Get("after") != "2" || q.Has("receiptCallId") {
			f.t.Error("unexpected observation", r.URL)
			return
		}
	}
	f.redeliver(c, r)
}

func (f *deliveryWorker) complete(c *websocket.Conn, r *http.Request) bool {
	op := r.URL.Query().Get("operation")
	var start struct{ Op, OpID string }
	if f.starts.Add(1) != 1 || c.ReadJSON(&start) != nil || start.Op != link.TurnStart || start.OpID != op {
		f.t.Error("unexpected native prompt")
		return false
	}
	done := map[string]any{"op": "event", "opId": op, "data": map[string]any{
		"type": "prompt_done", "stopReason": "end_turn", "usage": map[string]any{"model": map[string]int{"inputTokens": 17, "outputTokens": 5}},
	}}
	_ = c.WriteJSON(sandboxtest.TurnSnapshot(r, nil))
	for _, e := range sandboxtest.TurnEvents(conversationChunk(op, "agent_message_chunk", "answer"), done) {
		_ = c.WriteJSON(e)
	}
	var ack link.TurnDelivery
	if c.ReadJSON(&ack) != nil || !sandboxtest.ValidDelivery(ack, r) {
		f.t.Error("missing first ACK")
		return false
	}
	f.acks <- ack
	return true
}

func (f *deliveryWorker) redeliver(c *websocket.Conn, r *http.Request) {
	q := r.URL.Query()
	epoch, _ := strconv.ParseInt(q.Get("epoch"), 10, 64)
	d := link.TurnDelivery{Op: link.TurnConfirm, OpID: q.Get("operation"), ChatID: q.Get("chat"), Generation: r.Header.Get("X-Grasp-Generation"), Epoch: epoch, Position: 2}
	var ack link.TurnDelivery
	for range 3 {
		if c.WriteJSON(d) != nil || c.ReadJSON(&ack) != nil || !sandboxtest.ValidDelivery(ack, r) {
			f.t.Error("missing duplicate ACK")
			return
		}
		f.acks <- ack
	}
	ack.Op = link.TurnReleased
	_ = c.WriteJSON(ack)
}

func (f *deliveryWorker) next(t *testing.T) link.TurnDelivery {
	t.Helper()
	select {
	case ack := <-f.acks:
		return ack
	case <-time.After(10 * time.Second):
		t.Fatal("no delivery ACK")
		return link.TurnDelivery{}
	}
}

func (f *deliveryWorker) port(t *testing.T) int {
	t.Helper()
	origin, _ := sandboxtest.ACPServer(t)
	t.Cleanup(origin.Close)
	mux := http.NewServeMux()
	mux.Handle("/", origin.Config.Handler)
	mux.HandleFunc(link.TurnStartPath, f.serve)
	mux.HandleFunc(link.TurnObservePath, f.serve)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv.Listener.Addr().(*net.TCPAddr).Port
}

// Pause both before the INSERT and after it has executed inside the
// transaction. A positive admission in either interval cannot authorize ACK.
func blockFinal(t *testing.T, db *gorm.DB, inserted bool, blocked, resume chan struct{}) {
	t.Helper()
	hook := db.Callback().Create().Before("gorm:create")
	if inserted {
		hook = db.Callback().Create().After("gorm:create")
	}
	var once sync.Once
	if err := hook.Register("test:hold_reply", func(tx *gorm.DB) {
		if m, ok := tx.Statement.Dest.(*conversationschema.ConversationMessage); ok && m.Role == messageapi.ConversationMessageRoleAssistant {
			once.Do(func() { close(blocked); <-resume })
		}
	}); err != nil {
		t.Fatal(err)
	}
}

func TestFinalDeliveryPostgres(t *testing.T) {
	t.Run("before-insert", func(t *testing.T) { checkFinalDelivery(t, false) })
	t.Run("before-commit-takeover", func(t *testing.T) { checkFinalDelivery(t, true) })
}

func checkFinalDelivery(t *testing.T, takeover bool) {
	t.Helper()
	f := &deliveryWorker{t: t, acks: make(chan link.TurnDelivery, 5), discard: make(chan struct{}), takeover: takeover}
	blocked, resume := make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(resume) })
	discard := sync.OnceFunc(func() { close(f.discard) })
	defer release()
	defer discard()
	owner, peer, fg := deliveryEnvironment(t, f.port(t), func(db *gorm.DB) { blockFinal(t, db, takeover, blocked, resume) })
	fg.Driver = gateway.DriverE2B
	row := streamChatRow(t, owner, testProject(t, owner, nil))
	input := conversationopsapi.TurnInput{Text: "original", ClientMessageID: uuid.NewString()}
	start, err := owner.QueueTurn(row.ID, row.UserID, input)
	if err != nil {
		t.Fatal(err)
	}
	turn := start.UserMsgID
	select {
	case <-blocked:
	case <-time.After(10 * time.Second):
		t.Fatal("no terminal transaction")
	}
	retry := func() {
		t.Helper()
		ack, err := peer.QueueTurn(row.ID, row.UserID, input)
		if err != nil || ack.UserMsgID != turn {
			t.Fatal("changed admission", ack, err)
		}
	}
	for range 3 {
		retry()
	}
	history, err := peer.Messages(row.ID, row.UserID)
	if err != nil || len(history) != 1 || history[0].ID != turn {
		t.Fatal("uncommitted history", len(history), err)
	}
	if reply, _, err := peer.FinalReply(t.Context(), row.ID, turn); err != nil || reply != "" {
		t.Fatal("premature final receipt", reply, err)
	}
	select {
	case ack := <-f.acks:
		t.Fatalf("ACK before commit: %+v", ack)
	case <-time.After(100 * time.Millisecond):
	}
	checkPeerCannotPause(t, peer, row.SandboxID)
	release()
	first := f.next(t)
	if first.Position != 2 || first.ReplyID != "reply:"+turn || first.OpID != link.TurnOperation(turn) {
		t.Fatal(first)
	}
	assertFinalStored(t, peer, row.ID, turn, 2)
	checkPeerCannotPause(t, peer, row.SandboxID)
	var wantChecks int32
	if takeover {
		wantChecks++
		leaveAbandonedHead(t, owner, row.ID)
		peer.RestoreQueuedTurns()
	}
	discard()
	for range 3 {
		ack := f.next(t)
		expected := first
		if takeover {
			expected.Epoch++
		}
		if ack != expected {
			t.Fatalf("changed receipt %+v, want %+v", ack, expected)
		}
	}
	waitFor(t, "owner exit", owner.findQueue(row.ID).Idle)
	if takeover {
		waitFor(t, "delivery only", peer.findQueue(row.ID).Idle)
	}
	retry()
	assertFinalStored(t, peer, row.ID, turn, 2)
	if f.starts.Load() != 1 || f.checks.Load() != wantChecks {
		t.Fatal("unexpected dispatch count", f.starts.Load(), f.checks.Load())
	}
	if result, err := peer.sbx.(*SandboxService).CleanupIdle(t.Context(), row.UserID); err != nil || result != (sandboxapi.CleanupResult{Stopped: 1}) {
		t.Fatalf("peer cleanup after release = %+v, %v", result, err)
	}
	t.Logf("admissions=1+3+1 history=2 events=2 starts=1 receipt checks=%d ACKs=1+3 ledger=1 tokens=22", f.checks.Load())
}

func assertFinalStored(t *testing.T, s *Service, id, turn string, frames int) {
	t.Helper()
	rows, err := s.Messages(id, "alice")
	if err != nil || len(rows) != 2 || rows[1].ID != "reply:"+turn || rows[1].Content != "answer" || len(rows[1].Events) != frames || rows[1].Usage == nil || rows[1].Usage.Total() != 22 {
		t.Fatalf("invalid history %+v err=%v", rows, err)
	}
	assertDeliveryLedger(t, s, id, 0)
}

func assertDeliveryLedger(t *testing.T, s *Service, id string, incomplete int64) {
	t.Helper()
	reader := queries.ReaderFor(s.db)
	usage, err := reader.SessionUsage(t.Context(), id)
	if err != nil || usage.Reported != 1 || usage.Incomplete != incomplete {
		t.Fatal("report", usage, err)
	}
	events, err := reader.Events(t.Context(), ledgerapi.EventFilter{}, ledgerapi.EventCursor{})
	if err != nil || len(events) != 1 || events[0].InputTokens != 17 || events[0].OutputTokens != 5 || events[0].SessionID != id {
		t.Fatal("ledger", events, err)
	}
}

func (f *actionFixture) confirm(c *websocket.Conn, r *http.Request) {
	if !f.repeatDelivery {
		sandboxtest.ReleaseTurn(f.t, c, r)
		return
	}
	var first, repeated link.TurnDelivery
	if c.ReadJSON(&first) != nil || !sandboxtest.ValidDelivery(first, r) {
		f.t.Error("no original receipt")
		return
	}
	request := first
	request.Op, request.ReplyID = link.TurnConfirm, ""
	if c.WriteJSON(request) != nil || c.ReadJSON(&repeated) != nil || repeated != first {
		f.t.Error("receipt changed after action review")
		return
	}
	repeated.Op = link.TurnReleased
	_ = c.WriteJSON(repeated)
}

func TestFinalReceiptKeepsReviewPostgres(t *testing.T) {
	f := newActionFixture(t, messageapi.ToolCallStatusUnset, false)
	f.repeatDelivery = true
	r := runActionFixture(t, f)
	for _, node := range []*Service{r.owner, r.peer} {
		reply, events, err := node.FinalReply(t.Context(), r.key, r.a)
		if err != nil || reply != "reply:"+r.a || gateway.FinalPosition(r.a, events) == 0 {
			t.Fatal("missing original receipt", reply, err)
		}
		if actionEnqueue(t, node, r.key, "A") != r.a {
			t.Fatal("readmission changed the reviewed turn")
		}
		r.refresh(t, node)
	}
	err := r.peer.lookup(r.key).deliverReceipt(t.Context(), &conversationTurn{ID: r.a, Claim: "expired"}, &finalReceipt{})
	if !errors.Is(err, turnqueue.ErrQueueReplaced) {
		t.Fatal("retired owner still able to deliver", err)
	}
	r.assertPending(t, false)
	r.assertOperations(t, r.a)
	t.Log("unchanged receipt, review held B and C, original action=1 lookup=1")
}
