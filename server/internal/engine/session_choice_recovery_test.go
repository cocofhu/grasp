package engine

import (
	"testing"

	"github.com/cocofhu/grasp/internal/engine/api"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	runmodule "github.com/cocofhu/grasp/internal/run"
)

// Exercise the observed partial product and failed reply without touching a model or resubmitting a real run.
func TestWorkflowChoiceFailureWaitsForNewInput(t *testing.T) {
	graph := defaultWorkflowGraph(t)
	e, db := setupEngineGraph(t, graph)
	sessions := newSessionExecutionFixture()
	e.Sessions = sessions
	e.SessionRecords = runmodule.NewSessionExecution(db)
	e.SetAutoRetryMax(2)
	write := defaultSessionProducts(e.store, graph, sessions, 0)
	const choice = "Hello, Grasp"
	const followUp = "Complete the missing implementation plan using the saved choice."
	sessions.complete = func(turn api.Turn, receipt *api.TurnResult) error {
		if turn.NodeID == "clarify" && turn.Message.Text == choice {
			id := receipt.Scope.TurnID + ":requirement"
			const body = `{"title":"Health check","objective":"Return OK on /healthz","scope":["API"]}`
			name := mcp.ClarifiedRequirementArtifactName
			if _, err := e.store.Save(turn.RunID, turn.NodeID, name, "json", body); err != nil {
				return err
			}
			sessions.artifacts[id] = body
			receipt.Artifacts = []api.ArtifactRevision{{ArtifactID: id, Name: name, Revision: 1}}
			receipt.Status = string(models.WorkflowTurnFailed)
			receipt.Reply = &api.TurnReply{Error: "rpc error -32603: Internal error: turn failed: DeepSeek Messages stream: tool input is invalid JSON"}
			receipt.Completion = nil
			return nil
		}
		if err := write(turn, receipt); err != nil {
			return err
		}
		if turn.NodeID == "clarify" && turn.Message.Text == followUp {
			receipt.Completion = nil
		}
		return nil
	}
	run, err := e.StartRunFromPublishedWithFirstMessage("wf", nil, string(models.TriggerManual), "", nil, nil, "", &models.CompositeText{Text: "Open the health check task"}, LaunchChoice{Owner: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	waitRunStatus(t, db, run.ID, string(models.RunStatusWaitingHuman))
	send := func(key, text string, confirm bool) {
		t.Helper()
		if err := e.Reply(run.ID, "clarify", key, text, nil, nil, nil, confirm, false); err != nil {
			t.Fatal(err)
		}
	}
	send("choice-1", choice, false)
	waitRunStatus(t, db, run.ID, string(models.RunStatusWaitingHuman))
	send("choice-1", choice, false)
	var persisted models.Run
	if err := db.Take(&persisted, "id = ?", run.ID).Error; err != nil {
		t.Fatal(err)
	}
	if persisted.Status != models.RunStatusWaitingHuman || len(persisted.SessionFlow.Turns) != 2 || len(persisted.SessionFlow.Products) != 1 {
		t.Fatal("failed reply must retain one product and wait without a third turn")
	}
	t.Log("one partial product, waiting for input, duplicate choice produced no new turn")
	send("followup-1", followUp, false)
	waitRunStatus(t, db, run.ID, string(models.RunStatusWaitingHuman))
	send("confirmation", "Proceed with the plan", true)
	waitRunStatus(t, db, run.ID, string(models.RunStatusCompleted))
	assertSessionWorkflowResult(t, e, db, run.ID, models.RunStatusCompleted, 0, 0)
	sessions.mu.Lock()
	defer sessions.mu.Unlock()
	var clarify []api.Turn
	delivery := 0
	for _, turn := range sessions.deliveries {
		if turn.NodeID == "clarify" {
			clarify = append(clarify, turn)
		}
		if turn.NodeID == "deliver" {
			delivery++
		}
	}
	if len(clarify) != 4 || delivery != 1 {
		t.Fatalf("clarify turns %d, deliveries %d", len(clarify), delivery)
	}
	for i, turn := range clarify {
		if turn.StateRunID != clarify[0].StateRunID || turn.Message.Text != []string{"Open the health check task", choice, followUp, "Proceed with the plan"}[i] {
			t.Fatalf("unexpected turn %d", i)
		}
	}
	t.Log("new request and confirmation stayed in one StateRun, completed six nodes with one delivery")
}
