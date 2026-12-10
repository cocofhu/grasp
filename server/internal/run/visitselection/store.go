// Package visitselection stores the next-turn model routing fields of a Run visit.
package visitselection

import (
	"github.com/cocofhu/grasp/internal/models"
	runapi "github.com/cocofhu/grasp/internal/run/api"
	"gorm.io/gorm"
)

type Store struct{ db *gorm.DB }

func New(db *gorm.DB) Store { return Store{db: db} }

// Fields returns the next-turn routing fields carried by conv.
func Fields(conv *models.ReactConversation) runapi.VisitModelFields {
	return runapi.VisitModelFields{CurrentConfigurationID: conv.CurrentConfigurationID,
		CurrentModelID: conv.CurrentModelID, CurrentModelSet: conv.CurrentModelSet, CurrentReasoningEffort: conv.CurrentReasoningEffort,
		CurrentServiceTier: conv.CurrentServiceTier, ModelNotice: conv.ModelNotice}
}

func (s Store) Read(runID, nodeID string, iteration int) (runapi.VisitSelection, error) {
	var conv models.ReactConversation
	err := s.db.Where("run_id = ? AND node_id = ? AND iteration = ?", runID, nodeID, iteration).Order("id desc").First(&conv).Error
	if err != nil {
		return runapi.VisitSelection{}, err
	}
	return runapi.VisitSelection{ID: conv.ID, RunID: conv.RunID, NodeID: conv.NodeID, Iteration: conv.Iteration, Done: conv.Done,
		VisitModelFields: Fields(&conv)}, nil
}

func (s Store) Write(id uint, fields runapi.VisitModelFields) error {
	return s.db.Model(&models.ReactConversation{}).Where("id = ?", id).Updates(map[string]any{
		"current_configuration_id": fields.CurrentConfigurationID,
		"current_model_id":         fields.CurrentModelID,
		"current_model_set":        fields.CurrentModelSet,
		"current_reasoning_effort": fields.CurrentReasoningEffort,
		"current_service_tier":     fields.CurrentServiceTier,
		"model_notice":             string(fields.ModelNotice),
	}).Error
}

// KeepNewer copies the stored fields onto conv when they differ from
// atPrompt, the fields conv carried when its turn reached the provider. A
// turn saves its whole row afterwards, which would otherwise restore the
// choice it loaded over one written while it ran.
func (s Store) KeepNewer(conv *models.ReactConversation, atPrompt runapi.VisitModelFields) {
	if conv == nil || conv.ID == 0 {
		return
	}
	var stored models.ReactConversation
	if s.db.Select("current_configuration_id", "current_model_id", "current_model_set",
		"current_reasoning_effort", "current_service_tier", "model_notice").First(&stored, conv.ID).Error != nil {
		return
	}
	fields := Fields(&stored)
	if fields == atPrompt {
		return
	}
	conv.CurrentConfigurationID, conv.CurrentModelID, conv.CurrentModelSet = fields.CurrentConfigurationID, fields.CurrentModelID, fields.CurrentModelSet
	conv.CurrentReasoningEffort, conv.CurrentServiceTier, conv.ModelNotice = fields.CurrentReasoningEffort, fields.CurrentServiceTier, fields.ModelNotice
}
