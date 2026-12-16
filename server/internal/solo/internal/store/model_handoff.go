package store

import (
	"context"
	"errors"

	"github.com/cocofhu/grasp/internal/models"
)

func (s *Records) MarkModelHandoff(ctx context.Context, threadID string, sandboxID uint) error {
	return s.db.For(ctx).Model(&models.SoloSession{}).Where("id = ? AND sandbox_id = ?", threadID, sandboxID).
		Update("model_context_pending", true).Error
}

func (s *Records) SaveAgentHandoff(ctx context.Context, threadID string, sandboxID uint, previousAgent, nextAgent, language string) error {
	// The old profile's model choices must not be reused with the new Agent.
	result := s.db.For(ctx).Model(&models.SoloSession{}).
		Where("id = ? AND sandbox_id = ? AND agent_name = ? AND status = ?", threadID, sandboxID, previousAgent, models.SoloStatusRunning).
		Updates(map[string]any{
			"agent_name": nextAgent, "agent_language": language, "model_context_pending": true, "model_notice": "",
			"initial_configuration_id": "", "initial_model_id": "",
			"current_configuration_id": "", "current_model_id": "", "current_model_set": false,
			"current_reasoning_effort": "", "current_service_tier": "",
			"applied_configuration_id": "", "applied_model_id": "", "applied_model_set": false,
			"applied_reasoning_effort": "", "applied_service_tier": "",
		})
	if result.Error == nil && result.RowsAffected != 1 {
		return errors.New("session no longer matches the previous Agent")
	}
	return result.Error
}
