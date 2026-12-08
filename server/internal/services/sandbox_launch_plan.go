package services

import (
	"context"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"

	"github.com/cocofhu/grasp/internal/clicatalog"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

type agentLauncher interface {
	Prepare(profile, threadID, runID, sharedToken, name string, platform []sandbox.MCPServerSpec, agent agentapi.Agent, extra agentContainerExtra) (*preparedAgentContainer, error)
	CurrentBindings(agent agentapi.Agent, repos []models.SessionRepo) (model, git string, err error)
	CreateResident(ctx context.Context, spec sandbox.Spec, mcp []sandbox.MCPServerSpec, initializeWorkspace func(context.Context, *sandbox.Sandbox)) (*sandbox.Sandbox, *sandbox.ACPClient, error)
	ReconnectResident(ctx context.Context, target residentReconnectTarget) (*sandbox.Sandbox, *sandbox.ACPClient, error)
}

type residentReconnectTarget struct {
	ID                      uint
	Name, Password, Profile string
	Agent                   agentapi.Agent
	NotRunning              func() error
	PlatformMCP             func() []sandbox.MCPServerSpec
	Language                func() lang.Tag
}

// preparedAgentContainer is a reusable runtime bundle. Its host config home is
// retained until the live sandbox is replaced or destroyed, so a failed route
// change can put the previous configuration back without touching the workspace.
type preparedAgentContainer struct {
	spec             sandbox.Spec
	specs            []sandbox.MCPServerSpec
	backend          clicatalog.Backend
	modelFingerprint string
	// codexCredentialID and codexVersion identify the installed Codex login
	// copy; empty when the platform does not manage the login.
	codexCredentialID string
	codexVersion      string
}

func (s *SandboxService) prepareAgentContainer(profile, threadID, runID, sharedToken, name string, platformSpecs []sandbox.MCPServerSpec, agent agentapi.Agent, extra agentContainerExtra) (*preparedAgentContainer, error) {
	return s.launcher.Prepare(profile, threadID, runID, sharedToken, name, platformSpecs, agent, extra)
}
