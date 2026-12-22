package artifacttest

import (
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/internal/artifact"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/database"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/models"
)

func TestSQLiteContract(t *testing.T) {
	RunContract(t, func(t *testing.T, limit int64) Store {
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
		for id, status := range map[string]models.ConversationStatus{activeSession: models.ConversationStatusRunning, closedSession: models.ConversationStatusClosed} {
			if err := db.Create(&conversationschema.Conversation{ID: id, UserID: "owner", Status: status}).Error; err != nil {
				t.Fatal(err)
			}
		}
		return artifact.New(db, limit).API()
	})
}
