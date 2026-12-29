package handlers_test

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/cocofhu/grasp/internal/plugintest"
	apperr "github.com/cocofhu/grasp/kernel/errors"
	sessionapp "github.com/cocofhu/grasp/plugins/agent-loop/execution/session"
	"github.com/cocofhu/grasp/plugins/agent-loop/execution/session/sessiontest"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

func TestM4ConversationSubmitHTTPContract(t *testing.T) {
	plugintest.Requires(t, "reference")
	hn := newHarness(t)
	const recoverID = "m4-conversation-submit-recover"
	oldQueue := turnqueue.NewPendingStore(hn.db)
	if err := oldQueue.Save(recoverID, []turnqueue.PendingTurn{{ID: "old-pending", Payload: json.RawMessage(`{"Text":"original"}`)}}); err != nil {
		t.Fatal(err)
	}
	chat := &m4ConversationSubmitChatter{
		m4ConversationQueueChatter: m4ConversationQueueChatter{started: make(chan struct{}, 1)},
		steered:                    make(chan string, 2),
	}
	conversation := sessionapp.Open(sessiontest.Stores(hn.db, nil), hn.sandboxService(), hn.agents, sessiontest.Backend{Chat: chat})
	conversation.SetProjects(hn.h.Projects, hn.sandboxService())
	conversation.References.UseReferences(hn.features.References)
	hn.h.Conversation = conversation
	hn.h.Preview = newPreviewFixture(hn.db, hn.mgr)
	acp, port := sandboxtest.ACPServer(t)
	t.Cleanup(acp.Close)
	hn.fg.ACPPort = port
	project := "project-m4-conversation-submit-session"
	sbx := sandboxschema.Sandbox{
		Name: sandboxtest.LocalID("m4-conversation-submit"), ProjectID: project, ProjectOwner: "admin", Token: "test-password", SupportsACP: true,
		Status: sandboxstate.SandboxStatusRunning,
	}
	seedM4HTTPRows(t, hn, &sbx)
	hn.fg.Seed(sbx.Name)
	session := conversationschema.Conversation{ID: "m4-conversation-submit-session", ProjectID: project, SpaceID: "root", ChatID: "fixture-chat", UserID: "admin", SandboxID: sbx.ID, Status: sessionstate.Running}
	seedM4HTTPRows(t, hn, &session,
		&conversationschema.Conversation{ID: "closing", UserID: "admin", Status: sessionstate.Closing},
		&conversationschema.Conversation{ID: "closed", UserID: "admin", Status: sessionstate.Closed},
		&conversationschema.Conversation{ID: "private", UserID: "other", Status: sessionstate.Running},
		&conversationschema.Conversation{ID: recoverID, UserID: "admin", Status: sessionstate.Running},
	)
	t.Cleanup(func() { _, _ = hn.h.Conversation.Close(context.Background(), session.ID, session.UserID) })
	contract := newM4HTTPContract(t, hn)
	browser := func(id string) string { return "/api/conversations/" + id + "/turns" }
	embed := "/embed-api/conversations/" + session.ID + "/turns"
	valid := m4ConversationQueueBearer(t, hn, session.ID, session.UserID)
	contract.request("browser_malformed", http.MethodPost, browser(session.ID), "bad body", 400)
	contract.request("browser_empty", http.MethodPost, browser(session.ID), m4TurnInput(" \t"), 400)
	contract.request("browser_missing_owner", http.MethodPost, browser("private"), m4TurnInput("keep private"), 404)
	contract.request("browser_closing_precedes_content", http.MethodPost, browser("closing"), m4TurnInput(""), 409)
	contract.request("browser_closed_precedes_content", http.MethodPost, browser("closed"), m4TurnInput(""), 409)
	contract.request("browser_recovering", http.MethodPost, browser(recoverID), m4TurnInput("retry later"), 503)
	contract.request("browser_bad_command", http.MethodPost, browser(session.ID), m4TurnInput("/skill"), 400)
	contract.request("browser_missing_reference", http.MethodPost, browser(session.ID), map[string]any{
		"clientMessageId": uuid.NewString(), "text": "with ref", "references": []map[string]any{{"kind": "conversation", "target": "missing-reference"}},
	}, 404)
	contract.record("embed_anonymous", hn.doEmbed(http.MethodPost, embed, m4TurnInput("no token"), nil), 401)
	contract.record("embed_null", hn.doEmbed(http.MethodPost, embed, nil, valid), 400)

	contract.recordQueuedTurn("browser_first", hn.do(http.MethodPost, browser(session.ID), m4TurnInput("first")))
	select {
	case <-chat.started:
	case <-time.After(3 * time.Second):
		t.Fatal("first turn did not reach the original worker")
	}
	contract.requireM4TurnOrigins(session.ID, browser(session.ID), embed, valid)
	const steeringText = "  appended input  "
	steer := map[string]any{"text": steeringText, "steer": true, "clientMessageId": "8fc69a13-41f2-49d8-9143-bc43c723fb73"}
	first := hn.doEmbed(http.MethodPost, embed, steer, valid)
	original := first.Body.String()
	contract.record("embed_steer_joins", first, 200)
	select {
	case steered := <-chat.steered:
		if steered != steeringText {
			t.Fatalf("steered prompt = %q, want %q", steered, steeringText)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("steer did not reach the running Agent")
	}
	retry := hn.do(http.MethodPost, browser(session.ID), steer)
	if retry.Code != http.StatusOK || retry.Body.String() != original || len(chat.steered) != 0 {
		t.Fatalf("duplicate steer: %d %s, extra deliveries=%d", retry.Code, retry.Body, len(chat.steered))
	}
	steer["text"] = "different"
	if conflict := hn.do(http.MethodPost, browser(session.ID), steer); conflict.Code != http.StatusConflict {
		t.Fatalf("conflicting request returned %d", conflict.Code)
	}
	for waiting := 3; waiting <= 16; waiting++ {
		w := hn.do(http.MethodPost, browser(session.ID), m4TurnInput("keep queue waiting"))
		var count struct {
			Waiting int `json:"waiting"`
		}
		if w.Code != http.StatusAccepted || json.Unmarshal(w.Body.Bytes(), &count) != nil || count.Waiting != waiting {
			t.Fatalf("enqueue waiting %d: %d %s", waiting, w.Code, w.Body)
		}
	}
	contract.record("embed_full", hn.doEmbed(http.MethodPost, embed, m4TurnInput("full"), valid), 409)
	events, unsubscribe, err := hn.h.Conversation.Subscribe(session.ID, session.UserID, -1, "")
	if err != nil {
		t.Fatal(err)
	}
	defer unsubscribe()
	if _, err := hn.h.Conversation.Close(t.Context(), session.ID, session.UserID); err != nil {
		t.Fatal(err)
	}
	expectM4ConversationQueueInterrupted(t, events)
	contract.assertGolden("conversation_m4_submit_contract.json")
}

func m4TurnInput(text string) map[string]any {
	return map[string]any{"clientMessageId": uuid.NewString(), "text": text}
}

func (contract *m4HTTPContract) requireM4TurnOrigins(id, browser, embed string, valid map[string]string) {
	t, hn := contract.t, contract.harness
	t.Helper()
	embedded := m4TurnInput("embed waiting")
	embedded["embedded"] = false
	contract.recordQueuedTurn("embed_waiting", hn.doEmbed(http.MethodPost, embed, embedded, valid))
	browserInput := m4TurnInput("browser waiting")
	browserInput["embedded"] = true
	contract.recordQueuedTurn("browser_waiting", hn.do(http.MethodPost, browser, browserInput))
	pending, _, err := turnqueue.NewPendingStore(hn.db).Load()
	if err != nil || len(pending[id]) != 3 {
		t.Fatalf("expected active and two waiting turns: %v", err)
	}
	for i, item := range pending[id] {
		var stored struct{ Embedded bool }
		if err := json.Unmarshal(item.Payload, &stored); err != nil || stored.Embedded != (i == 1) {
			t.Fatalf("turn %d lost its authenticated entry point: %v", i, err)
		}
	}
}

type m4ConversationSubmitChatter struct {
	m4ConversationQueueChatter
	steered chan string
}

func (c *m4ConversationSubmitChatter) Steer(_ context.Context, _ uint, text string, _ []blob.PromptImage) (gateway.SteerStatus, error) {
	c.steered <- text
	return gateway.SteerDelivered, nil
}

func TestLegacyAnnotationReceiptReplay(t *testing.T) {
	hn := newHarness(t)
	hn.h.Preview = newPreviewFixture(hn.db, hn.mgr)
	const id = "annotation-replay"
	sb := sandboxschema.Sandbox{
		Name: sandboxtest.LocalID(id), ProjectID: id, ProjectOwner: "admin", Status: sandboxstate.SandboxStatusRunning,
	}
	seedM4HTTPRows(t, hn, &sb)
	seedM4HTTPRows(t, hn, &conversationschema.Conversation{
		ID: id, UserID: "admin", SandboxID: sb.ID, ProjectID: sb.ProjectID, SpaceID: "root", Status: sessionstate.Running,
	})
	post := map[string]func(string) *httptest.ResponseRecorder{
		"browser": func(body string) *httptest.ResponseRecorder {
			return hn.do(http.MethodPost, "/api/conversations/"+id+"/turns", json.RawMessage(body))
		},
	}
	if embedSelected() {
		valid := m4ConversationQueueBearer(t, hn, id, "admin")
		post["embedded"] = func(body string) *httptest.ResponseRecorder {
			return hn.doEmbed(http.MethodPost, "/embed-api/conversations/"+id+"/turns", json.RawMessage(body), valid)
		}
	}

	for _, steer := range []bool{false, true} {
		key, original := uuid.NewString(), uuid.NewString()
		// Freeze the pre-cleanup JSON layout independently of the current input type.
		wire := fmt.Sprintf(`{"clientMessageId":"%s","text":"edit","annotations":[{"jsonPath":"title","quote":"Title","truncated":true},{"selector":"#title","note":"move","tagName":"h1"}],"steer":%t}`, key, steer)
		receipt := turnqueueschema.ChatReceipt{
			SessionID: id, RequestID: key, TurnID: original, Digest: fmt.Sprintf("%x", sha256.Sum256([]byte(wire))),
		}
		status, field, want := http.StatusAccepted, "userMsgId", original
		if steer {
			receipt.SteerOutcome = string(turnqueue.SteerOutcomeJoined)
			status, field, want = http.StatusOK, "steer", receipt.SteerOutcome
		}
		seedM4HTTPRows(t, hn, &receipt)
		for route, send := range post {
			if w := send(wire); w.Code != status || parseJSON(t, w)[field] != want {
				t.Fatalf("%s retry did not reuse the %s receipt: %d %s", route, field, w.Code, w.Body)
			}
			for _, changed := range []string{strings.Replace(wire, "edit", "different", 1), strings.Replace(wire, "move", "keep", 1)} {
				if w := send(changed); w.Code != http.StatusConflict || parseJSON(t, w)["code"] != string(apperr.RequestConflict) {
					t.Fatalf("%s changed request should conflict with the %s receipt: %d %s", route, field, w.Code, w.Body)
				}
			}
		}
	}
}
