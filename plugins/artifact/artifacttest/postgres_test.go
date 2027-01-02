package artifacttest

import (
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

func TestPostgresContract(t *testing.T) {
	RunContract(t, func(t *testing.T, limit int64) Store {
		t.Helper()
		db := databasetest.Temporary(t)
		for id, status := range map[string]sessionstate.Status{activeSession: sessionstate.Running, closedSession: sessionstate.Closed} {
			if err := db.Create(&conversationschema.Conversation{ID: id, UserID: "owner", Status: status}).Error; err != nil {
				t.Fatal(err)
			}
		}
		return New(t, db, limit).API()
	})
}
