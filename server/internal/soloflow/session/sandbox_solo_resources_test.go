package session_test

import (
	"errors"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/soloflow/session"
	"gorm.io/gorm"
)

func TestSoloResourceSandboxUsesOwnedProjectAndConversationNamespace(t *testing.T) {
	for _, scenario := range []struct {
		name         string
		selected     string
		user         string
		namespace    string
		wantNotFound bool
	}{
		{name: "current project", selected: "current", user: "owner", namespace: "session"},
		{name: "other project", selected: "other", user: "owner", wantNotFound: true},
		{name: "unowned guest", selected: "unowned", user: "owner", wantNotFound: true},
		{name: "wrong owner", selected: "foreign", user: "owner", wantNotFound: true},
		{name: "no project guest", user: "owner"},
		{name: "missing guest", selected: "missing", user: "owner"},
		{name: "another account", selected: "current", user: "other", wantNotFound: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "solo-resources.db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := database.Close(db); err != nil {
					t.Error(err)
				}
			})
			ids := seedResourceProjects(t, db)
			row := models.SoloSession{ID: "session", UserID: "owner", ProjectID: "project", AgentName: "alice", SandboxID: ids[scenario.selected], Status: models.SoloStatusRunning}
			if err := db.Create(&row).Error; err != nil {
				t.Fatal(err)
			}
			got, err := session.NewSoloService(db, nil, nil, nil).ResourceSandbox(row.ID, scenario.user)
			if scenario.wantNotFound {
				var coded *apperr.Error
				if !errors.As(err, &coded) || coded.Code != apperr.SessionNotFound || coded.Status != http.StatusNotFound {
					t.Fatalf("authorization error = %v", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if got.RunID != scenario.namespace || (scenario.namespace == "" && got.ID != 0) {
				t.Fatalf("resident = %d/%q, want namespace %q", got.ID, got.RunID, scenario.namespace)
			}
		})
	}
}

func seedResourceProjects(t *testing.T, db *gorm.DB) map[string]uint {
	t.Helper()
	residents := []models.Sandbox{
		{ID: 101, Name: "current", ProjectID: new("project"), ProjectOwner: "owner"},
		{ID: 102, Name: "other", ProjectID: new("elsewhere"), ProjectOwner: "owner"},
		{ID: 103, Name: "unowned"},
		{ID: 104, Name: "foreign", ProjectID: new("foreign"), ProjectOwner: "other"},
	}
	ids := map[string]uint{"missing": 200}
	for _, resident := range residents {
		if err := db.Create(&resident).Error; err != nil {
			t.Fatal(err)
		}
		ids[resident.Name] = resident.ID
	}
	return ids
}
