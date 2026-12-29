// Package credential owns the installation secret and device authorization store.
package credential

import (
	"context"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/agent/credentials/api"
	"github.com/cocofhu/grasp/plugins/agent/credentials/internal/app"
)

type Service = app.CredentialService
type GitHubDeviceFlowService = app.GitHubDeviceFlowService
type CodexDeviceFlowService = app.CodexDeviceFlowService

func New(db *gorm.DB, remove func(context.Context, string) error) *Service {
	return app.NewCredentialService(db, remove)
}

func NewRemoval(db *gorm.DB) api.Removal { return app.NewRemoval(db) }

func NewGitHubDeviceFlow(creds *Service, clientID func() string, webBase, apiBase string) *GitHubDeviceFlowService {
	return app.NewGitHubDeviceFlowService(creds, clientID, webBase, apiBase)
}

func NewCodexDeviceFlow(creds *Service, baseURL string) *CodexDeviceFlowService {
	return app.NewCodexDeviceFlowService(creds, baseURL)
}
