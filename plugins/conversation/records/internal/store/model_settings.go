package store

import (
	"context"
	"strings"

	"github.com/cocofhu/grasp/plugins/conversation/records/api"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

// SaveCurrentModelSelection compares all inputs to route resolution. A stale
// partial patch must be resolved again against the winning configuration.
func (s *Records) SaveCurrentModelSelection(ctx context.Context, expected *api.Session, configuration, model, effort, tier string) (bool, error) {
	change := s.db.For(ctx).WithContext(ctx).Model(&conversationschema.Conversation{}).
		Where("id = ? AND chat_version = ? AND status = ? AND workspace_deleted = ?", expected.ID, expected.ChatVersion, expected.Status, false).
		Where("COALESCE(current_configuration_id, '') = ? AND COALESCE(current_model_id, '') = ?", expected.CurrentConfigurationID, expected.CurrentModelID).
		Where("COALESCE(current_reasoning_effort, '') = ? AND COALESCE(current_service_tier, '') = ?", expected.CurrentReasoningEffort, expected.CurrentServiceTier).
		Updates(map[string]any{
			"current_configuration_id": configuration, "current_model_id": model,
			"current_reasoning_effort": effort, "current_service_tier": tier, "model_notice": "",
		})
	return change.RowsAffected == 1, change.Error
}

func appliedRoute(configuration, model, effort, tier string) map[string]any {
	return map[string]any{
		"applied_configuration_id": configuration, "applied_model_id": model,
		"applied_reasoning_effort": effort, "applied_service_tier": strings.TrimSpace(tier), "model_notice": "",
	}
}

func (s *Records) RememberAppliedRoute(id, configuration, model, effort, tier string) error {
	return s.connection().Model(&conversationschema.Conversation{}).Where("id = ?", id).Updates(appliedRoute(configuration, model, effort, tier)).Error
}
