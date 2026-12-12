package engine

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
)

// seedLegacyQueue represents a run persisted before launch validation
// changed. The old dispatcher still drains these records during rollout.
func (e *Engine) seedLegacyQueue(workflowID string, inputs map[string]any, trigger string) (*models.Run, error) {
	def, err := e.workflows.Head(workflowID)
	if err != nil {
		return nil, err
	}
	graph := def.Graph
	if err := e.snapshotCaps(&graph); err != nil {
		return nil, err
	}
	if inputs == nil {
		inputs = map[string]any{}
	}
	vars, err := resolveStartVars(graph, inputs, nil)
	if err != nil {
		return nil, err
	}
	run := &models.Run{ID: "run-" + uuid.NewString()[:8], WorkflowID: def.ID, WorkflowName: def.Name,
		WorkflowVersion: def.Version, Status: models.RunStatusQueued, Trigger: trigger, Inputs: inputs, Graph: graph,
		Priority: models.PriorityNormal, McpToken: mcp.NewToken(), Checkpoints: map[string]map[string]any{}}
	if err := e.createQueuedRun(context.Background(), run, vars, workflowID, time.Now()); err != nil {
		return nil, err
	}
	e.signalDispatch()
	return run, nil
}
