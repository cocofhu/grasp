package runview

import (
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/internal/models"
)

func TestVisitsExposeStableExecutionIDs(t *testing.T) {
	latest, history, _ := Visits([]models.StateRun{
		{ID: 3, NodeID: "implement", Iteration: 1, Status: models.NodeRunStatusFailed},
		{ID: 8, NodeID: "implement", Iteration: 2, Status: models.NodeRunStatusCompleted, DurationSec: 47},
	}, func(events []models.AcpEvent) []models.AcpEvent { return events })
	visits := history["implement"]
	if len(visits) != 2 || visits[0]["visitId"] != uint(3) || visits[1]["visitId"] != uint(8) || visits[1]["iteration"] != 2 || visits[1]["durationSec"] != 47 {
		t.Fatalf("wrong visits: %+v", visits)
	}
	if got, ok := latest["implement"].(gin.H); !ok || got["visitId"] != uint(8) {
		t.Fatal("missing latest visit identity")
	}
}
