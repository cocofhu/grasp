package handlers_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"sync"
	"testing"

	"github.com/google/uuid"
	"gorm.io/gorm"

	conversationschema "github.com/cocofhu/grasp/internal/conversation/schema"
	conversationopsapi "github.com/cocofhu/grasp/internal/conversationops/api"
	sessionapp "github.com/cocofhu/grasp/internal/conversationops/session"
	"github.com/cocofhu/grasp/internal/gateway/sandboxtest"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/repositories"
	"github.com/cocofhu/grasp/internal/sandboxops/resident"
	"github.com/cocofhu/grasp/internal/tokenledger/ledgertest"
	"github.com/cocofhu/grasp/internal/turnqueue"
	turnqueueschema "github.com/cocofhu/grasp/internal/turnqueue/schema"
)

func TestConversationSteerEndpoints(t *testing.T) {
	hn := newHarness(t)
	hn.h.Conversation = sessionapp.New(hn.db, nil, hn.h.Agents, repositories.New(hn.db, nil, nil))
	if err := hn.db.Create(&conversationschema.Conversation{ID: "closed", UserID: "admin", Status: models.ConversationStatusClosed}).Error; err != nil {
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

func TestInlineSteerAfterPeerDrain(t *testing.T) {
	hn := newHarness(t)
	session := seedSocketProject(t, hn)
	chat := sandboxtest.NewRestoreChat(true)
	release := sync.OnceFunc(func() { close(chat.Release) })
	defer release()
	owner := hn.conversationService()
	owner.SetChatterForTest(chat)
	sbx := resident.New(hn.db, hn.mgr, hn.agents, nil, resident.Options{}, ledgertest.Writer(hn.db))
	peer := sessionapp.New(hn.db, sbx, hn.h.Agents, nil)
	peer.SetProjects(hn.h.Projects, sbx)
	peer.SetChatterForTest(chat)
	hn.h.Conversation = peer

	// Delay the admitting server's HTTP response until the owner has run
	// the input as its own turn and removed it from the durable queue.
	pending := turnqueue.NewPendingStore(hn.db)
	if err := hn.db.Callback().Query().After("gorm:query").Register("test:wait_for_peer_drain", func(tx *gorm.DB) {
		row, ok := tx.Statement.Dest.(*turnqueueschema.ChatQueueEdit)
		if !ok || !row.Done || !row.Applied {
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
