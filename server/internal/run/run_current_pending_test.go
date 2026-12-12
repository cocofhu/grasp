package run_test

import (
	"testing"

	runmodule "github.com/cocofhu/grasp/internal/run"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/models"
)

func pendingAutoGraph() models.Graph {
	clarify := &models.AgentCapabilities{Interaction: models.InteractionClarify, Reads: []string{"*"}}
	return models.Graph{Nodes: []models.Node{
		{ID: "clarify", Type: "agent", Label: "需求澄清", Caps: clarify},
		{ID: "impl", Type: "agent", Label: "实现", Caps: &models.AgentCapabilities{Interaction: models.InteractionAuto, Reads: []string{"*"}}},
	}}
}

func TestCurrentNodeRequiresTheExactSessionVisit(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	s := runmodule.New(db)
	run := models.Run{ID: "r", Status: models.RunStatusRunning, Graph: pendingAutoGraph(), SessionFlow: &models.RunSessionFlow{NodeID: "clarify"}}
	prior := models.StateRun{RunID: run.ID, NodeID: "clarify", Status: models.NodeRunStatusRunning, Iteration: 1}
	wait := models.StateRun{RunID: run.ID, NodeID: "clarify", Status: models.NodeRunStatusWaitingHuman, Iteration: 2}
	for _, row := range []any{&run, &prior, &wait} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	run.SessionFlow.VisitID = wait.ID
	for _, status := range []models.RunStatus{models.RunStatusRunning, models.RunStatusWaitingHuman} {
		run.Status = status
		got := s.CurrentNodes([]models.Run{run})[run.ID]
		if got.Kind != runmodule.CurrentKindClarify || got.Iteration != 2 || got.State != models.NodeStateWaitingHuman || got.Mode != models.NodeModeManual {
			t.Fatalf("status %v, got %+v", status, got)
		}
	}
	run.SessionFlow.VisitID = prior.ID
	if got := s.CurrentNodes([]models.Run{run})[run.ID]; got.State != models.NodeStateRunning || got.Iteration != 1 {
		t.Fatalf("selected wrong visit: %+v", got)
	}
	run.SessionFlow.VisitID = wait.ID + 1
	if got := s.CurrentNodes([]models.Run{run}); len(got) != 0 {
		t.Fatalf("stale visit became current: %+v", got)
	}
}
