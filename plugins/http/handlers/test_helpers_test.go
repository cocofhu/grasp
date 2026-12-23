package handlers_test

import (
	"testing"

	"gorm.io/gorm"

	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	identityfixtures "github.com/cocofhu/grasp/plugins/identity/accounts/fixtures"
)

func enableAdmin(t *testing.T, db *gorm.DB) {
	t.Helper()
	if err := identityfixtures.SetAdministrator(db, "admin"); err != nil {
		t.Fatal(err)
	}
}

func seedAgent(t *testing.T, hn *harness, name string) {
	t.Helper()
	if err := hn.h.Agents.Save(agentapi.Agent{
		AcpBackend: clicatalog.BackendCursor,
		Name:       name,
		Files:      []agentapi.AgentFile{{Path: "AGENTS.md", Content: "# hi"}},
	}); err != nil {
		t.Fatalf("save agent: %v", err)
	}
}

func seedArtifactOwner(t *testing.T, db *gorm.DB, id string) {
	t.Helper()
	row := conversationschema.Conversation{ID: id, UserID: "admin", Title: "fixture", Status: sessionstate.Running}
	if err := db.FirstOrCreate(&row, "id = ?", id).Error; err != nil {
		t.Fatal(err)
	}
}
