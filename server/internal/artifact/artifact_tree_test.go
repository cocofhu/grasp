package artifact_test

import (
	"testing"

	"github.com/cocofhu/grasp/internal/artifact"
	"github.com/cocofhu/grasp/internal/databasetest"

	"github.com/cocofhu/grasp/internal/models"
)

func TestArtifactSaveOverwriteBumpsRevision(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	arts := artifact.NewLegacyService(db)
	db.Create(&models.SoloSession{ID: "run-wf", UserID: "alice"})

	if _, err := arts.Save("run-wf", "n", "out.md", "markdown", "x"); err != nil {
		t.Fatal(err)
	}
	if _, err := arts.Save("run-wf", "n2", "out.md", "markdown", "y"); err != nil {
		t.Fatal(err)
	}
	rec, _ := arts.GetRecord("run-wf", "out.md")
	if rec.Revision != 2 {
		t.Fatalf("overwrite: %+v", rec)
	}
}
