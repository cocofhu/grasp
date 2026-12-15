package store

import (
	"context"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/solo/api"
)

// SavedTurnStates reads only identity and status, independent of the loaded
// transcript page. An attachment placeholder is not a completed reply.
func (s *Records) SavedTurnStates(ctx context.Context, sessionID string, ids []string) (map[string]api.TurnState, error) {
	var rows []models.SoloMessage
	err := s.connection().WithContext(ctx).Select("id", "role", "turn_id", "status").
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
		case models.SoloMessageStatusOK, models.SoloMessageStatusContextNew, models.SoloMessageStatusContextCompact:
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
