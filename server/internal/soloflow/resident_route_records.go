package soloflow

import (
	"context"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/visitmodel"
	"gorm.io/gorm"
)

// ResidentRouteRecords supplies the saved Solo selection and its handoff writes.
type ResidentRouteRecords struct{ db database.Handle }

func NewResidentRouteRecords(db *gorm.DB) ResidentRouteRecords {
	return ResidentRouteRecords{db: database.NewHandle(db)}
}

func (r ResidentRouteRecords) load(threadID string, id uint) (*models.SoloSession, error) {
	var session models.SoloSession
	if err := r.db.For(context.Background()).Where("id = ? AND sandbox_id = ?", threadID, id).First(&session).Error; err != nil {
		return nil, err
	}
	return &session, nil
}

func (r ResidentRouteRecords) selectConfiguration(agent agentapi.Agent, id string) (agentapi.Agent, error) {
	return visitmodel.SelectConfiguration(r.db.For(context.Background()), agent, id)
}

func (r ResidentRouteRecords) markHandoff(id uint, threadID string) error {
	return r.db.For(context.Background()).Model(&models.SoloSession{}).Where("id = ? AND sandbox_id = ?", threadID, id).Update("model_context_pending", true).Error
}

func (r ResidentRouteRecords) saveRoute(id uint, threadID, modelFingerprint, host string, port int) error {
	return r.db.For(context.Background()).Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&models.Sandbox{}).Where("id = ?", id).Updates(map[string]any{"model_binding_fingerprint": modelFingerprint, "host": host, "acp_port": port}).Error; err != nil {
			return err
		}
		return tx.Model(&models.SoloSession{}).Where("id = ? AND sandbox_id = ?", threadID, id).Update("model_context_pending", true).Error
	})
}
