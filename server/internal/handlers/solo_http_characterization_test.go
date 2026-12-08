package handlers_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/workflow"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/project"
	"github.com/cocofhu/grasp/internal/services"
)

func TestM4SoloHTTPContract(t *testing.T) {
	hn := newHarness(t)
	hn.h.Solo = services.NewSoloService(hn.db, hn.h.Sbx, hn.h.Agents, project.New(hn.db, nil, workflow.ClearProjectDefaults))
	stamp := time.Date(2025, time.January, 2, 10, 0, 0, 0, time.UTC)
	closedAt := stamp.Add(time.Hour)
	seedM4HTTPRows(t, hn,
		&models.SoloSession{ID: "solo-stopped", UserID: "admin", Title: "Stopped session", AgentName: "fixture-agent", AgentLanguage: "en",
			Status: models.SoloStatusStopped, CreatedAt: stamp, UpdatedAt: stamp.Add(2 * time.Hour), LastActiveAt: &stamp},
		&models.SoloSession{ID: "solo-closed", UserID: "admin", Title: "Closed session", AgentName: "fixture-agent",
			Status: models.SoloStatusClosed, CreatedAt: stamp, UpdatedAt: closedAt, ClosedAt: &closedAt},
		&models.SoloSession{ID: "solo-foreign", UserID: "other-user", Title: "Foreign session", AgentName: "fixture-agent",
			Status: models.SoloStatusStopped, CreatedAt: stamp, UpdatedAt: stamp.Add(3 * time.Hour)},
		&models.SoloMessage{ID: "message-a", SessionID: "solo-stopped", TurnID: "turn-a", Role: models.SoloMessageRoleUser,
			Content: "Show the plan.", CreatedAt: stamp},
		&models.SoloMessage{ID: "message-b", SessionID: "solo-stopped", TurnID: "turn-a", Role: models.SoloMessageRoleAssistant,
			Content: "First review the draft.", CreatedAt: stamp.Add(time.Minute)},
	)
	c := newM4HTTPContract(t, hn)
	const sessions = "/api/solo/sessions"
	stopped := sessions + "/solo-stopped"
	closed := sessions + "/solo-closed"
	w := httptest.NewRecorder()
	hn.r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, sessions, nil))
	c.record("list_requires_session", w, http.StatusUnauthorized)
	c.request("list_owned", http.MethodGet, sessions, nil, http.StatusOK)
	c.request("list_active_includes_stopped", http.MethodGet, sessions+"?status=active", nil, http.StatusOK)
	c.request("get_owned", http.MethodGet, stopped, nil, http.StatusOK)
	c.request("get_foreign", http.MethodGet, sessions+"/solo-foreign", nil, http.StatusNotFound)
	c.request("get_missing", http.MethodGet, sessions+"/solo-missing", nil, http.StatusNotFound)
	c.request("messages_legacy", http.MethodGet, stopped+"/messages", nil, http.StatusOK)
	c.request("messages_first_page", http.MethodGet, stopped+"/messages?limit=1", nil, http.StatusOK)
	c.request("messages_empty_page", http.MethodGet, closed+"/messages?limit=1", nil, http.StatusOK)
	c.request("stop_already_stopped", http.MethodPost, stopped+"/stop", nil, http.StatusOK)
	c.request("resume_closed", http.MethodPost, closed+"/resume", nil, http.StatusConflict)
	c.request("wake_stopped", http.MethodPost, stopped+"/wake", nil, http.StatusConflict)
	c.request("rename_empty", http.MethodPatch, stopped, map[string]string{"title": "  "}, http.StatusBadRequest)
	c.request("rename", http.MethodPatch, stopped, map[string]string{"title": "  Retitled session  "}, http.StatusOK)
	var row models.SoloSession
	if err := hn.db.First(&row, "id = ?", "solo-stopped").Error; err != nil || row.Title != "Retitled session" || row.Status != models.SoloStatusStopped {
		t.Fatalf("persisted Solo rename title=%q status=%q error=%v", row.Title, row.Status, err)
	}
	c.assertGolden("solo_m4_http_contract.json")
}
