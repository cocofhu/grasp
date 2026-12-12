package resident

import (
	"context"

	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

type agentLauncher interface {
	Prepare(profile, threadID, runID, sharedToken, name string, platform []sandbox.MCPServerSpec, agent agentapi.Agent, extra agentContainerExtra) (*sandboxapi.PreparedLaunch, error)
	CurrentBindings(agent agentapi.Agent, repos []models.SessionRepo) (model, git string, err error)
	CreateResident(ctx context.Context, spec sandbox.Spec, mcp []sandbox.MCPServerSpec, initializeWorkspace func(context.Context, *sandbox.Sandbox)) (*sandbox.Sandbox, *sandbox.ACPClient, error)
	ReconnectResident(ctx context.Context, target residentReconnectTarget) (*sandbox.Sandbox, *sandbox.ACPClient, error)
}

type residentReconnectTarget struct {
	RunID                   string
	ID                      uint
	Name, Password, Profile string
	Agent                   agentapi.Agent
	NotRunning              func() error
	PlatformMCP             func() []sandbox.MCPServerSpec
	Language                func() lang.Tag
}

func (s *Service) prepareAgentContainer(profile, threadID, runID, sharedToken, name string, platformSpecs []sandbox.MCPServerSpec, agent agentapi.Agent, extra agentContainerExtra) (*sandboxapi.PreparedLaunch, error) {
	return s.launcher.Prepare(profile, threadID, runID, sharedToken, name, platformSpecs, agent, extra)
}
