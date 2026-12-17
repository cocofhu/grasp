package handlers_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/cocofhu/grasp/internal/models"
	solosession "github.com/cocofhu/grasp/internal/soloflow/session"
)

func TestWorkflowDetailMatchesReceiptAfterRetry(t *testing.T) {
	hn := newHarness(t)
	hn.h.WorkflowTranscript = solosession.NewSoloService(hn.db, hn.sandboxService(), hn.h.Agents, nil).WorkflowTranscript
	const id, session = "with-retry", "shared-chat"
	first := models.StateRun{RunID: id, NodeID: "implement", Iteration: 1, Status: models.NodeRunStatusFailed}
	second := models.StateRun{RunID: id, NodeID: "implement", Iteration: 2, Status: models.NodeRunStatusCompleted, DurationSec: 47}
	seedM4HTTPRows(t, hn, &first, &second)
	delivery := models.WorkflowDeliveryID(id, models.WorkflowInitialRequest(second.ID, models.RunSessionTurnAutomatic))
	seedM4HTTPRows(t, hn,
		&models.Run{ID: id, Status: models.RunStatusCompleted, SessionID: session, ExecutionVersion: models.RunExecutionSession,
			SessionFlow: &models.RunSessionFlow{Owner: "admin", NodeID: "output", ControlTurns: map[uint][]string{second.ID: {delivery}}}},
		&models.WorkflowTurn{ID: delivery, RunID: id, SessionID: session, NodeID: second.NodeID, StateRunID: second.ID, Status: models.WorkflowTurnSucceeded},
	)
	type execution struct {
		VisitID     uint
		Iteration   int
		Status      models.NodeRunStatus
		DurationSec int
	}
	var detail struct {
		NodeRuns        map[string]execution
		NodeExecutions  map[string][]execution
		WorkflowSession struct {
			Transcript struct {
				Turns map[string]struct {
					VisitID uint
					Control bool
				}
			}
		}
	}
	response := hn.do(http.MethodGet, "/api/runs/"+id, nil)
	if err := json.Unmarshal(response.Body.Bytes(), &detail); err != nil || response.Code != http.StatusOK {
		t.Fatalf("GET run: HTTP %d, %v", response.Code, err)
	}
	history := detail.NodeExecutions["implement"]
	scope := detail.WorkflowSession.Transcript.Turns[delivery]
	want := execution{VisitID: second.ID, Iteration: 2, Status: models.NodeRunStatusCompleted, DurationSec: 47}
	if len(history) != 2 || history[0].VisitID != first.ID || history[1] != want || detail.NodeRuns["implement"] != want ||
		scope.VisitID != second.ID || !scope.Control {
		t.Fatalf("retry and receipt disagree: visits %+v, scope %+v", history, scope)
	}
}
