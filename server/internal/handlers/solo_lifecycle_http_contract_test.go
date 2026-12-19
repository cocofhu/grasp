package handlers_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"

	"github.com/cocofhu/grasp/internal/modelconfig/modelconfigtest"
	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/cocofhu/grasp/internal/models"
)

func TestM4SoloLifecycleHTTPContract(t *testing.T) {
	hn := newHarness(t)

	hn.h.Preview = newPreviewFixture(hn.db, hn.mgr)
	stamp := time.Date(2025, time.January, 3, 1, 2, 3, 0, time.UTC)
	config := modelconfigtest.Configuration{
		ID: "m4-solo-model-config", Name: "M4 Solo model", Backend: "codex", State: "active",
		Binding: modelrouting.Binding{Kind: "platform", ModelID: "gpt-6.1-sol", AuxiliaryModelIDs: []string{"gpt-6-astra"}},
	}
	seedM4HTTPRows(t, hn, &config)
	if err := hn.h.Agents.Save(agentapi.Agent{
		Name: "M4Solo", AcpBackend: "codex", ModelBinding: &modelrouting.Binding{Kind: "configuration", ConfigurationID: config.ID},
	}); err != nil {
		t.Fatal(err)
	}
	project := "project-with-model"
	sandbox := models.Sandbox{
		Name: "m4-solo-lifecycle", ProjectID: &project, ProjectOwner: "admin",
		Profile: "M4Solo", Purpose: models.SandboxPurposeSolo, Status: models.SandboxStatusRunning, CreatedAt: stamp, UpdatedAt: stamp,
	}
	seedM4HTTPRows(t, hn, &sandbox)
	hn.fg.Seed(sandbox.Name)
	session := models.SoloSession{
		ID: "with-model", ProjectID: project, SpaceID: "root", ChatID: "fixture-chat", UserID: "admin", Title: "Retain next-session choice", AgentName: "M4Solo", AgentLanguage: "en",
		SandboxID: sandbox.ID, Status: models.SoloStatusRunning, CreatedAt: stamp, UpdatedAt: stamp,
		CurrentModelSet: true, CurrentModelID: "gpt-6-astra", CurrentReasoningEffort: "high",
		AppliedConfigurationID: config.ID, AppliedModelSet: true, AppliedModelID: "gpt-6-astra", AppliedReasoningEffort: "high",
	}
	seedM4HTTPRows(t, hn,
		&session,
		&models.SoloSession{ID: "stopped", UserID: "admin", AgentName: "Missing", Status: models.SoloStatusStopped, CreatedAt: stamp, UpdatedAt: stamp},
		&models.SoloSession{ID: "no-resident", UserID: "admin", Status: models.SoloStatusRunning, CreatedAt: stamp, UpdatedAt: stamp},
	)
	contract := newM4HTTPContract(t, hn)
	base := "/api/solo/sessions/"
	contract.request("restart_active", http.MethodPost, base+"no-resident/restart", nil, http.StatusConflict)
	contract.request("restart_agent_missing", http.MethodPost, base+"stopped/restart", nil, http.StatusBadRequest)
	stop := contract.request("stop_without_sandbox", http.MethodPost, base+"no-resident/stop", nil, http.StatusOK).(map[string]any)
	delete(stop, "updatedAt")
	delete(stop, "lastActiveAt")
	contract.request("resume_agent_missing", http.MethodPost, base+"stopped/resume", nil, http.StatusBadRequest)
	contract.request("resume_obsolete_option", http.MethodPost, base+"stopped/resume", map[string]any{"backupId": 12}, http.StatusBadRequest)
	contract.request("wake_without_resident", http.MethodPost, base+"no-resident/wake", nil, http.StatusConflict)
	multiple := httptest.NewRequest(http.MethodPost, base+"stopped/resume", strings.NewReader(`{} {}`))
	multiple.Header.Set("Content-Type", "application/json")
	multiple.AddCookie(&http.Cookie{Name: "cf_session", Value: hn.cookie})
	w := httptest.NewRecorder()
	hn.r.ServeHTTP(w, multiple)
	contract.record("resume_multiple_values", w, http.StatusBadRequest)

	load := func(id string) models.SoloSession {
		t.Helper()
		var row models.SoloSession
		if err := hn.db.First(&row, "id = ?", id).Error; err != nil {
			t.Fatal(err)
		}
		return row
	}
	closeBefore := time.Now()
	closed := contract.request("close", http.MethodPost, base+"stopped/close", nil, http.StatusOK)
	closeAfter := time.Now()
	stopped := load("stopped")
	if stopped.ClosedAt == nil || stopped.Status != models.SoloStatusClosed {
		t.Fatalf("session not closed: %v", stopped.Status)
	}
	m4HTTPRequestTime(t, closed, "closedAt", *stopped.ClosedAt, closeBefore, closeAfter)
	m4HTTPRequestTime(t, closed, "updatedAt", stopped.UpdatedAt, closeBefore, closeAfter)
	m4HTTPRequestTime(t, closed, "lastActiveAt", *stopped.LastActiveAt, closeBefore, closeAfter)
	closedAgain := contract.request("close_idempotent", http.MethodPost, base+"stopped/close", nil, http.StatusOK)
	m4HTTPRequestTime(t, closedAgain, "closedAt", *stopped.ClosedAt, closeBefore, closeAfter)
	m4HTTPRequestTime(t, closedAgain, "updatedAt", stopped.UpdatedAt, closeBefore, closeAfter)
	m4HTTPRequestTime(t, closedAgain, "lastActiveAt", *stopped.LastActiveAt, closeBefore, closeAfter)
	contract.request("stop_closed", http.MethodPost, base+"stopped/stop", nil, http.StatusConflict)

	model := base + session.ID + "/model"
	embed := "/embed-api/solo/" + session.ID + "/model"
	valid := m4SoloQueueBearer(t, hn, session.ID, session.UserID)
	contract.request("model_malformed", http.MethodPost, model, "bad body", http.StatusBadRequest)
	contract.record("embed_model_anonymous", hn.doEmbed(http.MethodPost, embed, map[string]any{}, nil), http.StatusUnauthorized)
	contract.record("embed_model_invalid_effort", hn.doEmbed(http.MethodPost, embed, map[string]any{"reasoningEffort": "invalid"}, valid), http.StatusBadRequest)
	before := time.Now()
	toUltra := contract.request("model_effort", http.MethodPost, model, map[string]any{"reasoningEffort": "ultra"}, http.StatusOK)
	after := time.Now()
	current := load(session.ID)
	if current.CurrentModelID != "gpt-6-astra" || current.CurrentReasoningEffort != "ultra" || current.AppliedReasoningEffort != "high" {
		t.Fatalf("unexpected effort update: %q %q %q", current.CurrentModelID, current.CurrentReasoningEffort, current.AppliedReasoningEffort)
	}
	m4HTTPRequestTime(t, toUltra, "updatedAt", current.UpdatedAt, before, after)
	before = time.Now()
	toPrimary := contract.record("embed_model_explicit_primary", hn.doEmbed(http.MethodPost, embed, map[string]any{"modelId": "", "reasoningEffort": ""}, valid), http.StatusOK)
	after = time.Now()
	current = load(session.ID)
	if current.CurrentModelID != "" || !current.CurrentModelSet || current.CurrentReasoningEffort != "" || current.AppliedModelID != "gpt-6-astra" {
		t.Fatalf("unexpected explicit primary: %q %v %q %q", current.CurrentModelID, current.CurrentModelSet, current.CurrentReasoningEffort, current.AppliedModelID)
	}
	m4HTTPRequestTime(t, toPrimary, "updatedAt", current.UpdatedAt, before, after)
	contract.assertGolden("solo_m4_lifecycle_contract.json")
}
