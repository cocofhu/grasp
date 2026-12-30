package resident

import (
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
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
		InstallCodex: func(backend clicatalog.Backend, home, body string, env map[string]string) (string, string, error) {
			return s.chatLogins.Install(backend, home, body, env)
		},
	}
}

func launchMCPInput(in []agentapi.MCPServer) []gateway.MCPServerSpec {
	if in == nil {
		return nil
	}
	out := make([]gateway.MCPServerSpec, len(in))
	for i, server := range in {
		out[i] = gateway.MCPServerSpec(server)
	}
	return out
}

func launchAgentInput(agent agentapi.Agent) sandboxops.LaunchAgent {
	files := make(map[string]string, len(agent.Files))
	for _, file := range agent.Files {
		files[file.Path] = file.Content
	}
	return sandboxops.LaunchAgent{
		Files:           files,
		ExecutableFiles: agent.ExecutableFiles,
		Backend:         agent.AcpBackend, ModelBinding: agent.ModelBinding,
		Env: agent.Env, CredentialBindings: agent.CredentialBindings,
		Capabilities: agent.Capabilities, MCP: launchMCPInput(agent.MCP),
		ConfigRoot: agent.Layout.ConfigRoot, WorkspaceDir: agent.Layout.WorkspaceDir,
	}
}
