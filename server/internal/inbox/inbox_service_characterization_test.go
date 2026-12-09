package inbox_test

import (
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"

	"github.com/cocofhu/grasp/internal/inbox"
	"github.com/cocofhu/grasp/internal/models"
	runmodule "github.com/cocofhu/grasp/internal/run"
	"github.com/cocofhu/grasp/internal/textutil"
)

func TestEscapeLikeAndInboxHelpers(t *testing.T) {
	if got := textutil.EscapeLikePattern(`a%b_c\d`); got == `a%b_c\d` {
		t.Fatalf("escapeLikePattern unchanged: %q", got)
	}
	db := databasetest.TemporarySQLite(t)
	s := runmodule.New(db)
	g := models.Graph{Nodes: []models.Node{agentNode("r1", "澄清", testClarifyCaps)}}
	db.Create(&models.Run{ID: "run-ctx", Status: "waiting_human", Graph: g})
	db.Create(&models.ReactConversation{RunID: "run-ctx", NodeID: "r1", Iteration: 1})
	db.Create(&models.Gate{RunID: "run-ctx", NodeID: "r1", Iteration: 1, Title: "g", Resolved: false})
	db.Create(&models.StateRun{RunID: "run-ctx", NodeID: "r1", Iteration: 1, Status: "waiting_human"})

	if _, _, ok := s.InboxClarifyContext("run-ctx", "r1", 1); !ok {
		t.Fatal("ClarifyContext")
	}
	if inbox.ClarifyLabel(g, "r1") == "" {
		t.Fatal("ClarifyLabel")
	}
	if _, _, ok := s.InboxClarifyContext("missing", "r1", 1); ok {
		t.Fatal("missing clarify")
	}
}
