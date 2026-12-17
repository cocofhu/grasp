package soloflow

import (
	"context"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/models"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	soloapi "github.com/cocofhu/grasp/internal/solo/api"
	"github.com/cocofhu/grasp/internal/visitmodel"
	"gorm.io/gorm"
)

// ResidentRouteRecords supplies the saved Solo selection and its handoff writes.
type ResidentRouteRecords struct {
	db      database.Handle
	sandbox sandboxapi.SoloRouteWriter
	solo    soloapi.ModelHandoffWriter
	change  *sandboxapi.SoloAgentRoute
}

func NewResidentRouteRecords(db *gorm.DB, sandbox sandboxapi.SoloRouteWriter, solo soloapi.ModelHandoffWriter) ResidentRouteRecords {
	return ResidentRouteRecords{db: database.NewHandle(db), sandbox: sandbox, solo: solo}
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
	return r.solo.MarkModelHandoff(context.Background(), threadID, id)
}

func (r ResidentRouteRecords) saveRoute(id uint, threadID, modelFingerprint, host string, port int, language string) error {
	return r.db.For(context.Background()).Transaction(func(tx *gorm.DB) error {
		ctx := database.WithTx(tx.Statement.Context, tx)
		if r.change != nil {
			change := *r.change
			change.ModelFingerprint, change.Host, change.Port = modelFingerprint, host, port
			if err := r.sandbox.SaveSoloAgentRoute(ctx, id, change); err != nil {
				return err
			}
			return r.solo.SaveAgentHandoff(ctx, threadID, id, change.From, change.To, language)
		}
		if err := r.sandbox.SaveSoloRoute(ctx, id, modelFingerprint, host, port); err != nil {
			return err
		}
		return r.solo.MarkModelHandoff(ctx, threadID, id)
	})
}
