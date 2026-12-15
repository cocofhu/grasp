package session

import (
	"context"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/solo/api"
)

// TurnStates checks acknowledged IDs in one session. Snapshot the FIFO first:
// a turn completing during the read must be seen either there or in storage.
func (s *SoloService) TurnStates(ctx context.Context, id, user string, ids []string) (map[string]api.TurnState, error) {
	row, err := s.Require(id, user)
	if err != nil {
		return nil, err
	}
	if row.RunID != nil {
		return s.workflowTurnStates(ctx, id, *row.RunID, ids)
	}
	if s.runtime.RecoveryPending(id, false) {
		states := make(map[string]api.TurnState, len(ids))
		for _, key := range ids {
			states[key] = api.TurnUnknown
		}
		return states, nil
	}
	live := make(map[string]api.TurnState)
	if q := s.findQueue(id); q != nil {
		snapshot := q.Snapshot()
		for _, item := range snapshot.Items {
			key, _ := item["id"].(string)
			live[key] = api.TurnQueued
		}
		if key, ok := snapshot.ActiveItem["id"].(string); ok {
			live[key] = api.TurnActive
		}
	}
	states, err := s.SavedTurnStates(ctx, id, ids)
	if err != nil {
		return nil, err
	}
	for key := range states {
		if state, ok := live[key]; ok {
			states[key] = state
		}
	}
	return states, nil
}

// Workflow receipts are durable before queue admission. A status read must
// never wake a deferred worker or dispatch a queued turn.
func (s *SoloService) workflowTurnStates(ctx context.Context, id, runID string, ids []string) (map[string]api.TurnState, error) {
	rows, err := s.workflowTurns.Statuses(ctx, id, runID, ids)
	if err != nil {
		return nil, err
	}
	states := make(map[string]api.TurnState, len(ids))
	for _, key := range ids {
		states[key] = api.TurnAbsent
	}
	for _, row := range rows {
		states[row.ID] = workflowTurnState(row.Status)
	}
	return states, nil
}

func workflowTurnState(status models.WorkflowTurnStatus) api.TurnState {
	switch status {
	case models.WorkflowTurnQueued, models.WorkflowTurnSteering:
		return api.TurnQueued
	case models.WorkflowTurnPreparing, models.WorkflowTurnRunning:
		return api.TurnActive
	case models.WorkflowTurnSucceeded:
		return api.TurnSucceeded
	case models.WorkflowTurnFailed:
		return api.TurnFailed
	case models.WorkflowTurnStopped:
		return api.TurnStopped
	case models.WorkflowTurnJoined:
		return api.TurnJoined
	default:
		return api.TurnUnknown
	}
}
