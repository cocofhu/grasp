package handlers_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/cocofhu/grasp/kernel/lifecycle"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	embedapi "github.com/cocofhu/grasp/plugins/page-harness/embed/api"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/blob"
	"github.com/cocofhu/grasp/plugins/usage/api/tokens"
)

// recordQueuedTurn checks the generated ID before normalizing it in a snapshot.
func (c *m4HTTPContract) recordQueuedTurn(name string, w *httptest.ResponseRecorder) string {
	c.t.Helper()
	body := c.record(name, w, http.StatusAccepted).(map[string]any)
	id, _ := body["userMsgId"].(string)
	if uuid.Validate(id) != nil {
		c.t.Fatalf("%s: missing or invalid userMsgId in %v", name, body)
	}
	body["userMsgId"] = "<server-assigned UUID>"
	return id
}

func TestM4ConversationQueueHTTPContract(t *testing.T) {
	chat := &m4ConversationQueueChatter{started: make(chan struct{}, 1)}
	hn := newHarness(t, chat)

	hn.h.Preview = newPreviewFixture(hn.db, hn.mgr)
	acp, port := sandboxtest.ACPServer(t)
	t.Cleanup(acp.Close)
	hn.fg.ACPPort = port
	project := "project-m4-conversation-queue-session"
	sandbox := sandboxschema.Sandbox{
		Name: sandboxtest.LocalID("m4-conversation-queue"), ProjectID: project, ProjectOwner: "admin", Token: "test-password", SupportsACP: true,
		Status: sandboxstate.SandboxStatusRunning,
	}
	seedM4HTTPRows(t, hn, &sandbox)
	hn.fg.Seed(sandbox.Name)
	session := conversationschema.Conversation{
		ID: "m4-conversation-queue-session", ProjectID: project, SpaceID: "root", ChatID: "fixture-chat", UserID: "admin", SandboxID: sandbox.ID, Status: sessionstate.Running,
	}
	seedM4HTTPRows(t, hn, &session)
	t.Cleanup(func() { _, _ = hn.h.Conversation.Close(context.Background(), session.ID, session.UserID) })

	const cancel = "/turns/cancel"
	cold := map[string]string{"controlId": uuid.NewString(), "turnId": uuid.NewString()}
	const queue = "/queue"
	const missing = "/queue/missing"
	contract := newM4HTTPContract(t, hn)
	browser := "/api/conversations/" + session.ID
	contract.request("browser_cold_cancel", http.MethodPost, browser+cancel, cold, 404)
	contract.request("browser_cold_reorder", http.MethodPut, browser+queue, map[string]any{}, 200)
	contract.request("browser_cold_remove", http.MethodDelete, browser+missing, nil, 404)
	contract.request("browser_cold_steer", http.MethodPost, browser+missing+"/steer", nil, 404)
	contract.request("browser_missing_owner", http.MethodPost, "/api/conversations/missing"+cancel, cold, 404)
	contract.request("browser_malformed_reorder", http.MethodPut, browser+queue, "bad body", 400)

	embedRequest := checkM4EmbedQueue(t, contract, session)

	active := contract.recordQueuedTurn("browser_start", hn.do(http.MethodPost, browser+"/turns", map[string]any{"clientMessageId": uuid.NewString(), "text": "browser active"}))
	select {
	case <-chat.started:
	case <-time.After(3 * time.Second):
		t.Fatal("the original worker did not start the turn")
	}
	waiting := map[string]any{"clientMessageId": uuid.NewString(), "text": "embed waiting"}
	var first string
	if embedRequest != nil {
		first = contract.recordQueuedTurn("embed_start", embedRequest(http.MethodPost, "/turns", waiting))
	} else {
		// Keep both waiters in the FIFO when the browser is the only client.
		body := shareContractJSON(t, hn.do(http.MethodPost, browser+"/turns", waiting), http.StatusAccepted)
		first, _ = body["userMsgId"].(string)
	}
	second := contract.recordQueuedTurn("browser_append", hn.do(http.MethodPost, browser+"/turns", map[string]any{"clientMessageId": uuid.NewString(), "text": "browser waiting"}))
	events, unsubscribe, err := hn.h.Conversation.Subscribe(session.ID, session.UserID, -1, "")
	if err != nil {
		t.Fatal(err)
	}
	defer unsubscribe()
	activeID, firstID, secondID := expectM4ConversationQueueIDs(t, events)
	if active != activeID || first != firstID || second != secondID {
		t.Fatal("HTTP message IDs do not match the session queue")
	}
	assertTurnStates(t, hn.do(http.MethodGet, browser+"?turnId="+activeID+"&turnId="+firstID, nil), map[string]string{activeID: "active", firstID: "queued"})
	stop := map[string]string{"turnId": activeID, "controlId": uuid.NewString()}
	if embedRequest != nil {
		contract.record("embed_reorder", embedRequest(http.MethodPut, queue, map[string]any{"ids": []string{secondID, firstID}}), 200)
	}
	contract.request("browser_duplicate_reorder", http.MethodPut, browser+queue, map[string]any{"ids": []string{secondID, secondID}}, 409)
	if embedRequest != nil {
		contract.record("embed_remove_active", embedRequest(http.MethodDelete, queue+"/"+activeID, nil), 409)
		contract.record("embed_steer_active", embedRequest(http.MethodPost, queue+"/"+activeID+"/steer", nil), 200)
		contract.record("embed_steer_pending", embedRequest(http.MethodPost, queue+"/"+secondID+"/steer", nil), 200)
		contract.record("embed_remove_pending", embedRequest(http.MethodDelete, queue+"/"+firstID, nil), 200)
		assertTurnStates(t, embedRequest(http.MethodGet, "?turnId="+firstID, nil), map[string]string{firstID: "absent"})
		contract.record("embed_removed_turn", embedRequest(http.MethodDelete, queue+"/"+firstID, nil), 409)
		shareContractJSON(t, embedRequest(http.MethodDelete, queue+"/"+secondID, nil), http.StatusOK)
	} else {
		for _, turn := range []string{firstID, secondID} {
			shareContractJSON(t, hn.do(http.MethodDelete, browser+queue+"/"+turn, nil), http.StatusOK)
		}
		// The browser cannot cancel after draining starts.
		shareContractJSON(t, hn.do(http.MethodPost, browser+cancel, stop), http.StatusOK)
	}

	hn.h.Shutdown = lifecycle.NewCoordinator(time.Minute)
	hn.shutdownCoordinator().BeginDraining()
	response := contract.request("browser_drain", http.MethodPost, browser+cancel, stop, 503)
	drain := response.(map[string]any)
	grace, ok := drain["grace_remaining_seconds"].(json.Number)
	seconds, err := grace.Int64()
	if !ok || err != nil || seconds < 1 || seconds > 60 {
		t.Fatalf("invalid grace remaining on drain: %#v", drain)
	}
	drain["grace_remaining_seconds"] = "<time remaining>"
	if embedRequest != nil {
		body := contract.record("embed_cancel_while_draining", embedRequest(http.MethodPost, cancel, stop), 200).(map[string]any)
		if body["turnId"] != activeID || body["controlId"] != stop["controlId"] {
			t.Fatalf("wrong control result: %v", body)
		}
		body["turnId"], body["controlId"] = "<server-assigned UUID>", "<control UUID>"
	}
	expectM4ConversationQueueInterrupted(t, events)
	contract.assertConversationGolden("conversation_m4_queue_contract.json")
}

func checkM4EmbedQueue(t *testing.T, contract *m4HTTPContract, session conversationschema.Conversation) func(string, string, any) *httptest.ResponseRecorder {
	t.Helper()
	hn := contract.harness
	const cancel = "/turns/cancel"
	cold := map[string]string{"controlId": uuid.NewString(), "turnId": uuid.NewString()}
	const queue = "/queue"
	const missing = "/queue/missing"
	embed := "/embed-api/conversations/" + session.ID
	if !embedSelected() {
		for _, route := range []struct{ method, suffix string }{
			{http.MethodPost, "/turns"}, {http.MethodPost, cancel}, {http.MethodPut, queue},
			{http.MethodDelete, missing}, {http.MethodPost, missing + "/steer"},
		} {
			path := embed + route.suffix
			assertEmbedRouteAbsent(t, hn.doEmbed(route.method, path, nil, nil), path)
		}
		return nil
	}
	valid := m4ConversationQueueBearer(t, hn, session.ID, session.UserID)
	wrongSession := m4ConversationQueueBearer(t, hn, "a-different-session", session.UserID)
	wrongOwner := m4ConversationQueueBearer(t, hn, session.ID, "a-different-owner")
	embedRequest := func(method, suffix string, body any) *httptest.ResponseRecorder {
		return hn.doEmbed(method, embed+suffix, body, valid)
	}
	contract.record("embed_wrong_session", hn.doEmbed(http.MethodPut, embed+queue, map[string]any{}, wrongSession), 401)
	contract.record("embed_wrong_owner", hn.doEmbed(http.MethodDelete, embed+missing, nil, wrongOwner), 401)
	contract.record("embed_anonymous_steer", hn.doEmbed(http.MethodPost, embed+missing+"/steer", nil, nil), 401)
	contract.record("embed_cold_cancel", embedRequest(http.MethodPost, cancel, cold), 404)
	contract.record("embed_cold_reorder_null", embedRequest(http.MethodPut, queue, nil), 200)
	contract.record("embed_cold_remove", embedRequest(http.MethodDelete, missing, nil), 404)
	contract.record("embed_cold_steer", embedRequest(http.MethodPost, missing+"/steer", nil), 404)
	contract.record("embed_malformed_reorder", embedRequest(http.MethodPut, queue, "bad body"), 400)
	return embedRequest
}

func expectM4ConversationQueueIDs(t *testing.T, events <-chan turnqueue.Event) (string, string, string) {
	t.Helper()
	var state map[string]any
	select {
	case event := <-events:
		state = event.Payload
	case <-time.After(3 * time.Second):
		t.Fatal("no current queue snapshot")
	}
	pending, _ := state["items"].([]map[string]any)
	active, _ := state["activeItem"].(map[string]any)
	if len(pending) != 2 || active["text"] != "browser active" || pending[0]["text"] != "embed waiting" || pending[1]["text"] != "browser waiting" {
		t.Fatalf("browser and drawer did not share the same FIFO: %v", state)
	}
	activeID, _ := active["id"].(string)
	firstID, _ := pending[0]["id"].(string)
	secondID, _ := pending[1]["id"].(string)
	if activeID == "" || firstID == "" || secondID == "" {
		t.Fatalf("missing existing item identifier: %v", state)
	}
	return activeID, firstID, secondID
}

func expectM4ConversationQueueInterrupted(t *testing.T, events <-chan turnqueue.Event) {
	t.Helper()
	deadline := time.NewTimer(3 * time.Second)
	defer deadline.Stop()
	for {
		select {
		case event, more := <-events:
			if !more {
				t.Fatal("events closed before the original terminal frame")
			}
			if event.Event == "turn_done" {
				if event.Payload["interrupted"] != true || event.Payload["waiting"] != 0 {
					t.Fatalf("wrong terminal frame: %v", event.Frame())
				}
				return
			}
		case <-deadline.C:
			t.Fatal("drawer cancel did not stop the browser worker")
		}
	}
}

func m4ConversationQueueBearer(t *testing.T, hn *harness, sessionID, user string) map[string]string {
	t.Helper()
	ticket, _, err := hn.drawer.IssueTicket(t.Context(), embedapi.EmbedClaims{
		Kind: embedapi.EmbedConversation, SessionID: sessionID,
		Username: user, GraspOrigin: "https://grasp.example",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, token, _, err := hn.drawer.ExchangeTicket(t.Context(), ticket)
	if err != nil {
		t.Fatal(err)
	}
	return bearerHeader(token)
}

type m4ConversationQueueChatter struct{ started chan struct{} }

func (c *m4ConversationQueueChatter) ChatWithTimeout(ctx context.Context, _ uint, _ string, _ []blob.PromptImage, _ time.Duration, _ *message.ChatExecution, _ func(json.RawMessage)) (*tokens.TokenUsage, tokens.TokenUsageByModel, error) {
	c.started <- struct{}{}
	<-ctx.Done()
	return nil, nil, ctx.Err()
}

func (*m4ConversationQueueChatter) Cancel(uint) {}

func (*m4ConversationQueueChatter) Steer(context.Context, uint, string, []blob.PromptImage) (gateway.SteerStatus, error) {
	return gateway.SteerDeclined, nil
}
