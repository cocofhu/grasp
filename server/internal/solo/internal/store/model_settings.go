package store

import (
	"strings"

	"github.com/cocofhu/grasp/internal/models"
)

func (s *Records) SaveCurrentModelSelection(id, configuration, model, effort, tier string) error {
	return s.connection().Model(&models.SoloSession{}).Where("id = ? AND workspace_deleted = ?", id, false).Updates(map[string]any{
		"current_configuration_id": configuration, "current_model_id": model, "current_model_set": true,
		"current_reasoning_effort": effort, "current_service_tier": tier, "model_notice": "",
	}).Error
}

func appliedRoute(configuration, model, effort, tier string) map[string]any {
	return map[string]any{
		"applied_configuration_id": configuration, "applied_model_id": model, "applied_model_set": true,
		"applied_reasoning_effort": effort, "applied_service_tier": strings.TrimSpace(tier), "model_notice": "",
	}
}

func (s *Records) RememberAppliedRoute(id, configuration, model, effort, tier string) error {
	return s.connection().Model(&models.SoloSession{}).Where("id = ?", id).Updates(appliedRoute(configuration, model, effort, tier)).Error
}
