// Package agentcatalog assembles the Agent and shared workspace services.
package agentcatalog

import (
	"github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/agentcatalog/internal/app"
)

const AgentExportSchemaVersion = app.AgentExportSchemaVersion

type (
	Options = app.Options
	Service = app.AgentService
	Shared  = app.SharedAgentService
)

func New(root string, options Options) *Service {
	return app.New(root, options)
}

func NewShared(root string) *Shared {
	return app.NewSharedAgentService(root)
}

func DefaultSharedAgentRoot(profilesRoot string) string {
	return app.DefaultSharedAgentRoot(profilesRoot)
}

var (
	_ api.Profiles        = (*Service)(nil)
	_ api.Workspace       = (*Service)(nil)
	_ api.RuntimeProfiles = (*Service)(nil)
	_ api.Provisioning    = (*Service)(nil)
	_ api.SharedSettings  = (*Shared)(nil)
)
