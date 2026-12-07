package services

import (
	"github.com/cocofhu/grasp/internal/models"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

type agentLauncher interface {
	Prepare(profile, threadID, runID, sharedToken, name string, platform []sandbox.MCPServerSpec, agent Agent, extra agentContainerExtra) (*preparedAgentContainer, error)
	CurrentBindings(agent Agent, repos []models.SessionRepo) (model, git string, err error)
	ReconnectMCP(servers []MCPServer, vars map[string]string) []sandbox.MCPServerSpec
}

// preparedAgentContainer is a reusable runtime bundle. Its host config home is
// retained until the live sandbox is replaced or destroyed, so a failed route
// change can put the previous configuration back without touching the workspace.
type preparedAgentContainer struct {
	spec             sandbox.Spec
	specs            []sandbox.MCPServerSpec
	backend          models.AcpBackend
	modelFingerprint string
	// codexCredentialID and codexVersion identify the installed Codex login
	// copy; empty when the platform does not manage the login.
	codexCredentialID string
	codexVersion      string
}

func (s *SandboxService) prepareAgentContainer(profile, threadID, runID, sharedToken, name string, platformSpecs []sandbox.MCPServerSpec, agent Agent, extra agentContainerExtra) (*preparedAgentContainer, error) {
	return s.launcher.Prepare(profile, threadID, runID, sharedToken, name, platformSpecs, agent, extra)
}
