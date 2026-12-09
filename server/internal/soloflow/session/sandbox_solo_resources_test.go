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

func TestSoloResourceSandboxUsesOwnedGeneration(t *testing.T) {
	for _, scenario := range []struct {
		name         string
		selected     string
		user         string
		wantRun      string
		wantNotFound bool
	}{
		{name: "current generation", selected: "current", user: "owner", wantRun: "solo-current"},
		{name: "wrong session", selected: "other-session", user: "owner"},
		{name: "wrong purpose", selected: "wrong-purpose", user: "owner"},
		{name: "no selected generation", user: "owner"},
		{name: "missing generation", selected: "missing", user: "owner"},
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
			ids := seedResourceSandboxGenerations(t, db)
			row := models.SoloSession{ID: "session", UserID: "owner", SandboxID: ids[scenario.selected], Status: models.SoloStatusRunning}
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
			if got.RunID != scenario.wantRun || (scenario.wantRun == "" && got.ID != 0) {
				t.Fatalf("resident = %d/%q, want namespace %q", got.ID, got.RunID, scenario.wantRun)
			}
		})
	}
}

func seedResourceSandboxGenerations(t *testing.T, db *gorm.DB) map[string]uint {
	t.Helper()
	residents := []models.Sandbox{
		{ID: 101, Name: "previous", RunID: "solo-previous", ThreadID: "session", Purpose: models.SandboxPurposeSolo},
		{ID: 102, Name: "current", RunID: "solo-current", ThreadID: "session", Purpose: models.SandboxPurposeSolo},
		{ID: 103, Name: "other-session", RunID: "solo-other", ThreadID: "foreign", Purpose: models.SandboxPurposeSolo},
		{ID: 104, Name: "wrong-purpose", RunID: "workflow", ThreadID: "session", Purpose: models.SandboxPurposeRun},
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
