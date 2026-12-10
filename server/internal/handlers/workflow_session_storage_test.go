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
	} {
		if err := hn.db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := hn.db.Create(&models.SoloSession{ID: "duplicate-session", UserID: "admin", RunID: &workflowRun}).Error; err == nil {
		t.Fatal("a second session was stored for the same run")
	}

	w := hn.do(http.MethodGet, "/api/solo/sessions?status=active", nil)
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
	if !slices.Equal(ids, []string{"personal-a", "personal-b"}) {
		t.Fatalf("personal Solo list returned %v", ids)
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
