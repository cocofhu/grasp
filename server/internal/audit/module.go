// Package audit binds the audit application to workspace callers.
package audit

import (
	"github.com/cocofhu/grasp/internal/audit/api"
	"github.com/cocofhu/grasp/internal/audit/internal/app"
	"github.com/cocofhu/grasp/internal/models"
	"gorm.io/gorm"
)

// Service is the database-backed implementation of the audit contract.
type Service = app.Service

func New(db *gorm.DB) *Service { return app.New(db) }

func ActorFromUsername(username string) api.Actor { return app.ActorFromUsername(username) }

func SystemActor() api.Actor { return app.SystemActor() }

func MaskSandboxEnvForAudit(env []models.EnvEntry) []map[string]any {
	return app.MaskSandboxEnvForAudit(env)
}
