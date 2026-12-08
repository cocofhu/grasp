package services

import (
	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/workspace"
	workspaceapi "github.com/cocofhu/grasp/internal/workspace/api"
	"gorm.io/gorm"
)

// The composition root can keep its existing settings wiring until phase 5.
type SettingsService = workspace.SettingsService

const (
	KeySandboxIdleTTLMin = workspaceapi.KeySandboxIdleTTLMin
	KeyMaxSandboxes      = workspaceapi.KeyMaxSandboxes
)

func NewSettingsService(db *gorm.DB, conc workspace.ConcurrencyController, sbx workspace.SandboxTuner, getConfig func() *config.Config) *SettingsService {
	return workspace.NewSettingsService(db, conc, sbx, getConfig)
}
