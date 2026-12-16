package store

import (
	"strings"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/models"
)

func (s *Records) SaveCurrentModelSelection(id, configuration, model, effort, tier string) error {
	return s.connection().Model(&models.SoloSession{}).Where("id = ?", id).Updates(map[string]any{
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

func (s *Records) SetModelContextPending(id string, pending bool) error {
	return s.connection().Model(&models.SoloSession{}).Where("id = ?", id).Update("model_context_pending", pending).Error
}

// RestoreModelSelection restores the applied route while the failed selection
// is still the one recorded for the session.
func (s *Records) RestoreModelSelection(row *models.SoloSession, configuration, model, effort, tier string) bool {
	result := s.connection().Model(&models.SoloSession{}).
		Where("id = ? AND current_model_id = ? AND current_model_set = ? AND COALESCE(current_reasoning_effort, '') = ? AND COALESCE(current_configuration_id, '') = ? AND COALESCE(current_service_tier, '') = ?",
			row.ID, row.CurrentModelID, row.CurrentModelSet, row.CurrentReasoningEffort, row.CurrentConfigurationID, row.CurrentServiceTier).
		Updates(map[string]any{
			"current_configuration_id": configuration, "current_model_id": model, "current_model_set": true,
			"current_reasoning_effort": effort, "current_service_tier": tier, "model_notice": apperr.ModelSwitchFailed,
		})
	return result.Error == nil && result.RowsAffected > 0
}

// PersistResolvedEffort records the inferred choice only while the previous
// effort is current, then updates the same in-process session record.
func (s *Records) PersistResolvedEffort(row *models.SoloSession, stored, resolved string) error {
	if row == nil || resolved == stored {
		return nil
	}
	result := s.connection().Model(&models.SoloSession{}).Where("id = ? AND COALESCE(current_reasoning_effort, '') = ?", row.ID, stored).
		Update("current_reasoning_effort", resolved)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected > 0 {
		row.CurrentReasoningEffort = resolved
	}
	return nil
}
