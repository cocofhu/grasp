package store

import (
	"context"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/solo/api"
)

// SavedTurnStates reads identity and status, plus the small control event
// for compactions. It never loads the event histories of assistant replies.
func (s *Records) SavedTurnStates(ctx context.Context, sessionID string, ids []string) (map[string]api.TurnState, error) {
	var rows []models.SoloMessage
	err := s.connection().WithContext(ctx).Select("id, role, turn_id, status, CASE WHEN status = ? THEN events END AS events", models.SoloMessageStatusContextCompact).
		Where("session_id = ? AND ((role <> ? AND id IN ?) OR (role = ? AND turn_id IN ?))",
			sessionID, models.SoloMessageRoleAssistant, ids, models.SoloMessageRoleAssistant, ids).
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	states := make(map[string]api.TurnState, len(ids))
	for _, id := range ids {
		states[id] = api.TurnAbsent
	}
	for _, row := range rows {
		id := row.ID
		if row.Role == models.SoloMessageRoleAssistant {
			id = row.TurnID
		}
		switch row.Status {
		case models.SoloMessageStatusContextCompact:
			states[id] = compactTurnState(compactEvent(row).State)
		case models.SoloMessageStatusOK, models.SoloMessageStatusContextNew:
			states[id] = api.TurnSucceeded
		case models.SoloMessageStatusFailed:
			states[id] = api.TurnFailed
		case models.SoloMessageStatusStopped:
			states[id] = api.TurnStopped
		default:
			if states[id] == api.TurnAbsent {
				states[id] = api.TurnRecorded
			}
		}
	}
	return states, nil
}

func compactTurnState(state CompactionState) api.TurnState {
	switch state {
	case CompactFailed:
		return api.TurnFailed
	case CompactCancelled:
		return api.TurnStopped
	case CompactUnknown:
		return api.TurnUnknown
	case compactRunning:
		return api.TurnActive
	case compactSkipped, compactCompleted, compactPending, compactSuperseded, compactApplied, CompactUnsupported:
		return api.TurnSucceeded
	}
	return api.TurnSucceeded // Legacy marker: the excerpt request was accepted.
}
