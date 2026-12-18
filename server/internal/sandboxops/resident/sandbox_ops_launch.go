package resident

import (
	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"

	"github.com/cocofhu/grasp/internal/clicatalog"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/sandboxops"
)

type sandboxLaunchAdapter struct {
	service *Service
}

func (a sandboxLaunchAdapter) planner() sandboxops.Launcher {
	s := a.service
	return sandboxops.Launcher{
		Env: s.env, CredentialReferences: s.credentialReferences,
		SelectedCredential: s.selectedCredential,
		ModelBinding:       s.modelBinding,
		WorkDir:            s.skills.WorkDir,
		SharedWorkDir:      a.sharedWorkDir,
		InstallCodex: func(backend clicatalog.Backend, home, body string, env map[string]string) (string, string, error) {
			return s.chatLogins.Install(backend, home, body, env)
		},
	}
}

func (a sandboxLaunchAdapter) sharedWorkDir() string {
	if a.service.shared == nil {
		return ""
	}
	return a.service.shared.WorkDir()
}

func launchMCPInput(in []agentapi.MCPServer) []sandbox.MCPServerSpec {
	if in == nil {
		return nil
	}
	out := make([]sandbox.MCPServerSpec, len(in))
	for i, server := range in {
		out[i] = sandbox.MCPServerSpec(server)
	}
	return out
}

func launchAgentInput(agent agentapi.Agent) sandboxops.LaunchAgent {
	return sandboxops.LaunchAgent{
		Backend: agent.AcpBackend, ModelBinding: agent.ModelBinding,
		Env: agent.Env, CredentialBindings: agent.CredentialBindings,
		Capabilities: agent.Capabilities, MCP: launchMCPInput(agent.MCP),
		ConfigRoot: agent.Layout.ConfigRoot, WorkspaceDir: agent.Layout.WorkspaceDir,
	}
}
