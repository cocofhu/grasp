package session

import (
	"maps"
	"testing"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/solo/api"
)

func TestWorkflowTurnStatesReadOnlyAndScoped(t *testing.T) {
	svc, _, _, db := newSoloFixture(t, 0, 2)
	runID := "workflow-run"
	const id = "workflow-session"
	row := models.SoloSession{ID: id, RunID: &runID, UserID: "alice", Status: models.SoloStatusRunning}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	svc.runtime.DeferWorkflowSettlement(id)
	receipts := []models.WorkflowTurn{
		{ID: "foreign", SessionID: "other", RunID: runID, Status: models.WorkflowTurnRunning},
		{ID: "other-run", SessionID: id, RunID: "another", Status: models.WorkflowTurnSucceeded},
	}
	keys := []string{"foreign", "other-run", "missing"}
	want := map[string]api.TurnState{"foreign": api.TurnAbsent, "other-run": api.TurnAbsent, "missing": api.TurnAbsent}
	for status, state := range map[models.WorkflowTurnStatus]api.TurnState{
		models.WorkflowTurnQueued:    api.TurnQueued,
		models.WorkflowTurnPreparing: api.TurnActive,
		models.WorkflowTurnRunning:   api.TurnActive,
		models.WorkflowTurnSteering:  api.TurnQueued,
		models.WorkflowTurnSucceeded: api.TurnSucceeded,
		models.WorkflowTurnFailed:    api.TurnFailed,
		models.WorkflowTurnStopped:   api.TurnStopped,
		models.WorkflowTurnJoined:    api.TurnJoined,
	} {
		key := string(status)
		keys = append(keys, key)
		want[key] = state
		receipts = append(receipts, models.WorkflowTurn{ID: key, SessionID: id, RunID: runID, Status: status})
	}
	if err := db.Create(&receipts).Error; err != nil {
		t.Fatal(err)
	}
	if got, err := svc.TurnStates(t.Context(), id, "bob", keys); err == nil || got != nil {
		t.Fatalf("other owner: %v, %v", got, err)
	}
	got, err := svc.TurnStates(t.Context(), id, "alice", keys)
	if err != nil || !maps.Equal(got, want) {
		t.Fatalf("turn states: %v, %v; want %v", got, err, want)
	}
	if !svc.runtime.Deferred(id) || svc.findQueue(id) != nil {
		t.Fatal("status read triggered workflow recovery")
	}
}
