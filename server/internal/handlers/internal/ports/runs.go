package ports

import (
	"context"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/internal/run"
	runapi "github.com/cocofhu/grasp/internal/run/api"
)

// Runs reads Run state and deletes a finished Run.
type Runs interface {
	RunCatalog
	RunExecution
}

// RunCatalog lists, reads, and deletes persisted Runs.
type RunCatalog interface {
	AggregateRunFailure(runID string, degradeNote prompts.Key) run.RunFailureInfo
	Delete(id string) error
	Get(id string) (models.Run, bool)
	List(statuses []models.RunStatus, wf string, sortOrder ...string) []models.Run
	ListPageByTags(statuses []models.RunStatus, wf string, tags []string, page int, pageSize int, sortOrder ...string) ([]models.Run, int64, error)
	Ping(ctx context.Context) error
	RunTags() []string
}

// RunExecution reads state from the current workflow execution.
type RunExecution interface {
	CurrentNodeIDs(runs []models.Run) map[string]string
	CurrentNodes(runs []models.Run) map[string]run.CurrentNode
	StateRun(runID string, nodeID string) (models.StateRun, bool)
	States(runID string) []models.StateRun
	TaskStates(runID string) []models.StateRun
	Variables(runID string) []runapi.Variable
}
