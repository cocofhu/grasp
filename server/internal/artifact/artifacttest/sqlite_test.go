package artifacttest

import (
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/internal/artifact"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/sandboxops"
)

func TestSQLiteContract(t *testing.T) {
	RunContract(t, func(t *testing.T, limit int64, runs map[string]bool) Store {
		t.Helper()
		db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "artifact.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := database.Close(db); err != nil {
				t.Error(err)
			}
		})
		for id, terminal := range runs {
			status := models.RunStatusRunning
			if terminal {
				status = models.RunStatusCompleted
			}
			if err := db.Create(&models.Run{ID: id, Status: status}).Error; err != nil {
				t.Fatal(err)
			}
		}
		return artifact.NewWithFileSave(db, limit, sandboxops.NewArtifactFileSave(db)).API()
	})
}
