package handlers_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"github.com/cocofhu/grasp/internal/models"
	solosession "github.com/cocofhu/grasp/internal/soloflow/session"
)

func TestWorkflowSessionStorage(t *testing.T) {
	hn := newHarness(t)
	hn.h.Solo = solosession.NewSoloService(hn.db, nil, hn.h.Agents, nil)
	const linkedSession = "workflow-session"
	const legacyRun = "existing-workflow-run"
	workflowRun := "session-workflow-run"
	if err := hn.db.Exec("INSERT INTO runs (id) VALUES (?)", legacyRun).Error; err != nil {
		t.Fatal(err)
	}
	if err := hn.db.Create(&models.Run{ID: workflowRun, SessionID: linkedSession, ExecutionVersion: models.RunExecutionSession}).Error; err != nil {
		t.Fatal(err)
	}
	assertWorkflowSessionRun(t, hn, legacyRun, "", models.RunExecutionLegacy)
	assertWorkflowSessionRun(t, hn, workflowRun, linkedSession, models.RunExecutionSession)
	for _, row := range []models.SoloSession{
		{ID: linkedSession, UserID: "admin", RunID: &workflowRun, Status: models.SoloStatusRunning},
		{ID: "personal-a", UserID: "admin", Status: models.SoloStatusRunning},
		{ID: "personal-b", UserID: "admin", Status: models.SoloStatusRunning},
		{ID: "personal-closed", UserID: "admin", Status: models.SoloStatusClosed},
	} {
		if err := hn.db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := hn.db.Create(&models.SoloSession{ID: "duplicate-session", UserID: "admin", RunID: &workflowRun}).Error; err == nil {
		t.Fatal("a second session was stored for the same run")
	}

	assertPersonalSessions(t, hn, "/api/solo/sessions?status=active", "personal-a", "personal-b")
	// The sidebar loads active and historical entries in one request.
	assertPersonalSessions(t, hn, "/api/solo/sessions", "personal-a", "personal-b", "personal-closed")
}

func assertPersonalSessions(t *testing.T, hn *harness, path string, want ...string) {
	t.Helper()
	w := hn.do(http.MethodGet, path, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("list: %d %s", w.Code, w.Body.String())
	}
	var body struct {
		Sessions []struct{ ID string } `json:"sessions"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, session := range body.Sessions {
		ids = append(ids, session.ID)
	}
	slices.Sort(ids)
	if !slices.Equal(ids, want) {
		t.Fatalf("%s returned %v, want %v", path, ids, want)
	}
}

func assertWorkflowSessionRun(t *testing.T, hn *harness, runID, sessionID string, version models.RunExecutionVersion) {
	t.Helper()
	var row models.Run
	if err := hn.db.Take(&row, "id = ?", runID).Error; err != nil {
		t.Fatal(err)
	}
	if row.SessionID != sessionID || row.ExecutionVersion != version {
		t.Fatalf("run %s has session %q and version %d, want %q and %d", runID, row.SessionID, row.ExecutionVersion, sessionID, version)
	}
}
