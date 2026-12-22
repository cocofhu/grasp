package artifact_test

import (
	"testing"

	"github.com/cocofhu/grasp/internal/artifact"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/internal/databasetest"
)

func TestArtifactSaveOverwriteBumpsRevision(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	arts := artifact.New(db, 0).Store
	db.Create(&conversationschema.Conversation{ID: "run-wf", UserID: "alice"})

	if _, err := arts.Save("run-wf", "out.md", "markdown", "x"); err != nil {
		t.Fatal(err)
	}
	if _, err := arts.Save("run-wf", "out.md", "markdown", "y"); err != nil {
		t.Fatal(err)
	}
	rec, _ := arts.GetRecord("run-wf", "out.md")
	if rec.Revision != 2 {
		t.Fatalf("overwrite: %+v", rec)
	}
}
