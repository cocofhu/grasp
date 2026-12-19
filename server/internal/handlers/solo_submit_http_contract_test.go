package handlers_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/sandboxgw/sandboxtest"

	"github.com/cocofhu/grasp/internal/plugintest"

	"github.com/cocofhu/grasp/internal/chatsession"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/sandboxgw"
	solosession "github.com/cocofhu/grasp/internal/soloflow/session"
)

func TestM4SoloSubmitHTTPContract(t *testing.T) {
	plugintest.Requires(t, "reference")
	hn := newHarness(t)
	const recoverID = "m4-solo-submit-recover"
	oldQueue := chatsession.NewPendingStore(hn.db)
	if err := oldQueue.Save("solo", recoverID, []chatsession.PendingTurn{{ID: "old-pending", Payload: json.RawMessage(`{"Text":"original"}`)}}); err != nil {
		t.Fatal(err)
	}
	solo := solosession.NewSoloService(hn.db, hn.sandboxService(), hn.h.Agents, nil)
	solo.SetProjects(hn.h.Projects, hn.sandboxService())
	hn.useReferences(t, solo)
	hn.h.Solo = solo
	hn.h.Preview = newPreviewFixture(hn.db, hn.mgr)
	chat := &m4SoloSubmitChatter{
		m4SoloQueueChatter: m4SoloQueueChatter{started: make(chan struct{}, 1)},
		steered:            make(chan string, 2),
	}
	hn.soloService().SetChatterForTest(chat)
	acp, port := sandboxtest.ACPServer(t)
	t.Cleanup(acp.Close)
	hn.fg.ACPPort = port
	project := "project-m4-solo-submit-session"
	sbx := models.Sandbox{
		Name: sandboxtest.LocalID("m4-solo-submit"), ProjectID: &project, ProjectOwner: "admin", Token: "test-password", Host: "127.0.0.1", ACPPort: port,
		Status: models.SandboxStatusRunning,
	}
	seedM4HTTPRows(t, hn, &sbx)
	hn.fg.Seed(sbx.Name)
	session := models.SoloSession{ID: "m4-solo-submit-session", ProjectID: project, SpaceID: "root", ChatID: "fixture-chat", UserID: "admin", SandboxID: sbx.ID, Status: models.SoloStatusRunning}
	seedM4HTTPRows(t, hn, &session,
		&models.SoloSession{ID: "stopped", UserID: "admin", Status: models.SoloStatusStopped},
		&models.SoloSession{ID: "closed", UserID: "admin", Status: models.SoloStatusClosed},
		&models.SoloSession{ID: "private", UserID: "other", Status: models.SoloStatusRunning},
		&models.SoloSession{ID: recoverID, UserID: "admin", Status: models.SoloStatusRunning},
	)
	t.Cleanup(func() { _ = hn.h.Solo.Cancel(session.ID, session.UserID) })
	contract := newM4HTTPContract(t, hn)
	browser := func(id string) string { return "/api/solo/sessions/" + id + "/turns" }
	embed := "/embed-api/solo/" + session.ID + "/turns"
	valid := m4SoloQueueBearer(t, hn, session.ID, session.UserID)
	body := func(text string) map[string]any { return map[string]any{"text": text} }
	contract.request("browser_malformed", http.MethodPost, browser(session.ID), "bad body", 400)
	contract.request("browser_empty", http.MethodPost, browser(session.ID), body(" \t"), 400)
	contract.request("browser_missing_owner", http.MethodPost, browser("private"), body("keep private"), 404)
	contract.request("browser_stopped_precedes_content", http.MethodPost, browser("stopped"), body(""), 409)
	contract.request("browser_closed_precedes_content", http.MethodPost, browser("closed"), body(""), 409)
	contract.request("browser_recovering", http.MethodPost, browser(recoverID), body("retry later"), 503)
	contract.request("browser_bad_command", http.MethodPost, browser(session.ID), body("/skill"), 400)
	contract.request("browser_missing_reference", http.MethodPost, browser(session.ID), map[string]any{
		"text": "with ref", "references": []map[string]any{{"kind": "solo", "target": "missing-reference"}},
	}, 404)
	contract.record("embed_anonymous", hn.doEmbed(http.MethodPost, embed, body("no token"), nil), 401)
	contract.record("embed_null", hn.doEmbed(http.MethodPost, embed, nil, valid), 400)

	contract.recordQueuedTurn("browser_first", hn.do(http.MethodPost, browser(session.ID), body("first")))
	select {
	case <-chat.started:
	case <-time.After(3 * time.Second):
		t.Fatal("first turn did not reach the original worker")
	}
	contract.recordQueuedTurn("embed_waiting", hn.doEmbed(http.MethodPost, embed, body("embed waiting"), valid))
	contract.recordQueuedTurn("browser_waiting", hn.do(http.MethodPost, browser(session.ID), body("browser waiting")))
	const steeringText = "  appended input  "
	contract.record("embed_steer_joins", hn.doEmbed(http.MethodPost, embed, map[string]any{"text": steeringText, "steer": true}, valid), 200)
	select {
	case steered := <-chat.steered:
		if steered != steeringText {
			t.Fatalf("steered prompt = %q, want %q", steered, steeringText)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("steer did not reach the running Agent")
	}
	for waiting := 3; waiting <= 16; waiting++ {
		w := hn.do(http.MethodPost, browser(session.ID), body("keep queue waiting"))
		var count struct {
			Waiting int `json:"waiting"`
		}
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &count) != nil || count.Waiting != waiting {
			t.Fatalf("enqueue waiting %d: %d %s", waiting, w.Code, w.Body)
		}
	}
	contract.record("embed_full", hn.doEmbed(http.MethodPost, embed, body("full"), valid), 409)
	events, unsubscribe, err := hn.h.Solo.Subscribe(session.ID, session.UserID, -1, "")
	if err != nil {
		t.Fatal(err)
	}
	defer unsubscribe()
	if err := hn.h.Solo.Cancel(session.ID, session.UserID); err != nil {
		t.Fatal(err)
	}
	expectM4SoloQueueInterrupted(t, events)
	contract.assertGolden("solo_m4_submit_contract.json")
}

type m4SoloSubmitChatter struct {
	m4SoloQueueChatter
	steered chan string
}

func (c *m4SoloSubmitChatter) Steer(_ context.Context, _ uint, text string, _ []models.PromptImage) (sandboxgw.SteerStatus, error) {
	c.steered <- text
	return sandboxgw.SteerDelivered, nil
}
