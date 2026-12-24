package handlers_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"gorm.io/gorm"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	sessionapp "github.com/cocofhu/grasp/plugins/agent-loop/execution/session"
	"github.com/cocofhu/grasp/plugins/agent-loop/execution/session/sessiontest"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/identity/usage/ledgertest"
	"github.com/cocofhu/grasp/plugins/projects/repositories"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/sandbox/manager/resident"
)

func TestConversationSteerEndpoints(t *testing.T) {
	hn := newHarness(t)
	hn.h.Conversation = sessionapp.Open(sessiontest.Stores(hn.db, repositories.New(hn.db, nil, nil)), nil, hn.h.Agents, nil)
	if err := hn.db.Create(&conversationschema.Conversation{ID: "closed", UserID: "admin", Status: sessionstate.Closed}).Error; err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/conversations/missing/queue/t1/steer", "/api/conversations/closed/queue/t1/steer"} {
		if res := hn.do(http.MethodPost, path, nil); res.Code != http.StatusNotFound {
			t.Fatalf("%s: %d %s", path, res.Code, res.Body)
		}
	}
	res := hn.do(http.MethodPost, "/api/conversations/missing/turns", map[string]any{"clientMessageId": uuid.NewString(), "text": "x", "steer": true})
	if res.Code != http.StatusNotFound {
		t.Fatalf("steered send to a missing session: %d %s", res.Code, res.Body)
	}
}

func TestSubmissionStorageFailure(t *testing.T) {
	hn := newHarness(t)
	session := seedSocketProject(t, hn)
	base := "/api/conversations/" + session.ID
	id := uuid.NewString()
	body := map[string]any{"clientMessageId": id, "text": "hello"}
	checkUnavailable := func(w *httptest.ResponseRecorder) {
		t.Helper()
		var failure apperr.Response
		if w.Code != http.StatusServiceUnavailable || json.Unmarshal(w.Body.Bytes(), &failure) != nil ||
			failure.Code != apperr.APIServiceUnavailable || strings.Contains(w.Body.String(), hn.payloadRoot) {
			t.Errorf("expected a retryable storage error, got HTTP %d %s", w.Code, w.Body)
		}
	}

	// Simulate an unavailable reservation table while receipts and payloads
	// remain accessible. Both checks must fail closed.
	if err := hn.db.Exec("ALTER TABLE chat_reservations RENAME TO unavailable_reservations").Error; err != nil {
		t.Fatal(err)
	}
	checkUnavailable(hn.do(http.MethodPost, base+"/turns", body))
	body["steer"] = true
	checkUnavailable(hn.do(http.MethodPost, base+"/turns", body))
	receipt := base + "/receipts/" + id
	checkState := func(want conversationopsapi.ReceiptState) {
		t.Helper()
		w := hn.do(http.MethodGet, receipt, nil)
		var got conversationopsapi.Receipt
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &got) != nil || got.State != want {
			t.Fatalf("expected %s, got HTTP %d %s", want, w.Code, w.Body)
		}
	}
	checkState(conversationopsapi.ReceiptUnknown)
	if err := hn.db.Exec("ALTER TABLE unavailable_reservations RENAME TO chat_reservations").Error; err != nil {
		t.Fatal(err)
	}
	checkState(conversationopsapi.ReceiptAbsent)

	// A failed database read must not authorize a retry or imply a conflict.
	if err := hn.db.Callback().Query().Before("gorm:query").Register("test:receipt_unavailable", func(tx *gorm.DB) {
		if _, ok := tx.Statement.Dest.(*turnqueueschema.ChatReceipt); ok {
			_ = tx.AddError(errors.New("receipt read failed"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	checkUnavailable(hn.do(http.MethodGet, receipt, nil))
	checkUnavailable(hn.do(http.MethodPost, base+"/turns", body))
}

func TestInlineSteerAfterPeerDrain(t *testing.T) {
	chat := sandboxtest.NewRestoreChat(true)
	hn := newHarness(t, chat)
	session := seedSocketProject(t, hn)
	release := sync.OnceFunc(func() { close(chat.Release) })
	defer release()
	owner := hn.conversationService()
	sbx := resident.New(sandboxtest.ResidentStores(hn.db), hn.mgr, hn.agents, nil, resident.Options{}, ledgertest.Writer(hn.db))
	peer := sessionapp.Open(sessiontest.Stores(hn.db, nil), sbx, hn.h.Agents, sessiontest.Backend{Chat: chat})
	peer.SetProjects(hn.h.Projects, sbx)
	hn.h.Conversation = peer

	// Delay the admitting server's HTTP response until the owner has run
	// the input as its own turn and removed it from the durable queue.
	pending := turnqueue.NewPendingStore(hn.db)
	if err := hn.db.Callback().Query().After("gorm:query").Register("test:wait_for_peer_drain", func(tx *gorm.DB) {
		row, ok := tx.Statement.Dest.(*turnqueueschema.ChatQueueEdit)
		if !ok || !row.Done || row.ErrorCode != "" {
			return
		}
		release()
		sandboxtest.WaitFor(t, "peer queue drained", func() bool {
			busy, err := pending.HasPending(session.ID)
			return err == nil && !busy
		})
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.QueueTurn(session.ID, session.UserID, conversationopsapi.TurnInput{ClientMessageID: uuid.NewString(), Text: "one"}); err != nil {
		t.Fatal(err)
	}
	sandboxtest.WaitFor(t, "first turn running", func() bool { return len(chat.Seen()) == 1 })
	res := hn.do(http.MethodPost, "/api/conversations/"+session.ID+"/turns", map[string]any{"clientMessageId": uuid.NewString(), "text": "two", "steer": true})
	var body conversationopsapi.QueueSteered
	if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &body) != nil ||
		body.Steer != turnqueue.SteerOutcomeNext || !slices.Equal(chat.Seen(), []string{"one", "two"}) {
		t.Fatalf("steer: HTTP %d %s, calls=%v", res.Code, res.Body, chat.Seen())
	}
}
