// Package credential owns the workspace secret and device authorization store.
package credential

import (
	"github.com/cocofhu/grasp/internal/credential/api"
	"github.com/cocofhu/grasp/internal/credential/internal/app"
	"gorm.io/gorm"
)

type Service = app.CredentialService
type GitHubDeviceFlowService = app.GitHubDeviceFlowService
type CodexDeviceFlowService = app.CodexDeviceFlowService

func New(db *gorm.DB, deleteModelConnections func(*gorm.DB, string) error) *Service {
	return app.NewCredentialService(db, deleteModelConnections)
}

func NewRemoval(db *gorm.DB) api.Removal { return app.NewRemoval(db) }

func NewGitHubDeviceFlow(creds *Service, clientID func() string) *GitHubDeviceFlowService {
	return app.NewGitHubDeviceFlowService(creds, clientID)
}

func NewCodexDeviceFlow(creds *Service, baseURL string) *CodexDeviceFlowService {
	return app.NewCodexDeviceFlowService(creds, baseURL)
}
