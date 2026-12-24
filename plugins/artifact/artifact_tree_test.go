package artifact_test

import (
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/artifact/artifacttest"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

func TestArtifactSaveOverwriteBumpsRevision(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	arts := artifacttest.New(t, db, 0).Store
	db.Create(&conversationschema.Conversation{ID: "run-wf", UserID: "alice"})

	if _, err := arts.Save("run-wf", "out.md", "markdown", "x"); err != nil {
		t.Fatal(err)
	}
	if _, err := arts.Save("run-wf", "out.md", "markdown", "y"); err != nil {
		t.Fatal(err)
	}
	rec, _, err := arts.GetRecord(t.Context(), "run-wf", "out.md")
	if err != nil {
		t.Fatal(err)
	}
	if rec.Revision != 2 {
		t.Fatalf("overwrite: %+v", rec)
	}
}
