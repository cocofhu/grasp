package handlers_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	auth "github.com/cocofhu/grasp/internal/identity/httpapi"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/project"
	"github.com/cocofhu/grasp/internal/services"
	"github.com/cocofhu/grasp/internal/workflow"
	"gorm.io/gorm"
)

func TestM4SoloRecordWritesAndExtras(t *testing.T) {
	hn := newHarness(t)
	hn.h.Solo = services.NewSoloService(hn.db, hn.h.Sbx, hn.h.Agents, project.New(hn.db, nil, workflow.ClearProjectDefaults))
	stamp := time.Date(2025, time.January, 2, 10, 0, 0, 0, time.UTC)
	seedM4HTTPRows(t, hn,
		&models.SoloSession{ID: "records-stopped", UserID: "admin", Title: "Stopped", AgentName: "records-agent", AgentLanguage: "en",
			Status: models.SoloStatusStopped, CreatedAt: stamp, UpdatedAt: stamp, LastActiveAt: &stamp,
			EnvSources: map[string]string{"PROJECT_Z": "project", "CREDENTIAL": "credential", "PROJECT_A": "project", "PLATFORM": "platform", "SYSTEM": "system", "AGENT": "agent"}},
		&models.SoloSession{ID: "records-closed", UserID: "admin", Title: "Closed", AgentName: "records-agent", AgentLanguage: "en",
			Status: models.SoloStatusClosed, CreatedAt: stamp, UpdatedAt: stamp, ClosedAt: &stamp},
		&models.SoloSession{ID: "records-running", UserID: "admin", Title: "Running", AgentName: "records-agent", AgentLanguage: "en",
			Status: models.SoloStatusRunning, CreatedAt: stamp, UpdatedAt: stamp, LastActiveAt: &stamp},
		&models.SoloSession{ID: "records-foreign", UserID: "another", Title: "Foreign", AgentName: "records-agent", Status: models.SoloStatusStopped,
			CreatedAt: stamp, UpdatedAt: stamp},
		&models.SoloMessage{ID: "records-closed-message", SessionID: "records-closed", Role: models.SoloMessageRoleUser,
			Content: "Existing history", CreatedAt: stamp},
	)
	const sessions = "/api/solo/sessions"
	c := newM4HTTPContract(t, hn)
	stopped, closed := sessions+"/records-stopped", sessions+"/records-closed"
	c.request("create_missing_agent", http.MethodPost, sessions, map[string]any{"agentName": "no-records-agent"}, http.StatusBadRequest)
	bad := httptest.NewRequest(http.MethodPost, sessions, nil)
	bad.Header.Set("Content-Type", "application/json")
	bad.AddCookie(&http.Cookie{Name: auth.CookieName, Value: hn.cookie})
	w := httptest.NewRecorder()
	hn.r.ServeHTTP(w, bad)
	c.record("create_invalid_body", w, http.StatusBadRequest)
	c.request("env_owner", http.MethodGet, stopped+"/env", nil, http.StatusOK)
	c.request("env_empty", http.MethodGet, closed+"/env", nil, http.StatusOK)
	c.request("env_foreign", http.MethodGet, sessions+"/records-foreign/env", nil, http.StatusNotFound)
	c.request("resources_no_sandbox", http.MethodGet, stopped+"/resources", nil, http.StatusOK)
	c.request("resources_foreign", http.MethodGet, sessions+"/records-foreign/resources", nil, http.StatusNotFound)
	c.request("keep_alive_missing_value", http.MethodPut, stopped+"/keep-alive", map[string]any{}, http.StatusBadRequest)
	c.request("keep_alive_closed", http.MethodPut, closed+"/keep-alive", map[string]any{"keepAlive": true}, http.StatusConflict)
	before := time.Now()
	kept := c.request("keep_alive_saved", http.MethodPut, stopped+"/keep-alive", map[string]any{"keepAlive": true}, http.StatusOK)
	var row models.SoloSession
	if err := hn.db.First(&row, "id = ?", "records-stopped").Error; err != nil || !row.KeepAlive {
		t.Fatalf("persisted keepAlive = %t, %v", row.KeepAlive, err)
	}
	m4HTTPRequestTime(t, kept, "updatedAt", row.UpdatedAt, before, time.Now())
	c.request("delete_running", http.MethodDelete, sessions+"/records-running", nil, http.StatusConflict)
	c.request("delete_foreign", http.MethodDelete, sessions+"/records-foreign", nil, http.StatusNotFound)
	c.request("delete_closed", http.MethodDelete, closed, nil, http.StatusOK)
	c.request("delete_again", http.MethodDelete, closed, nil, http.StatusNotFound)
	var oldMessage models.SoloMessage
	if err := hn.db.First(&oldMessage, "id = ?", "records-closed-message").Error; !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("deleted session retained its old message: %v", err)
	}

	c.assertGolden("solo_m4_records_contract.json")
}
