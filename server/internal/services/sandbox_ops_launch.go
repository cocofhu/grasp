package services

import (
	"github.com/cocofhu/grasp/internal/models"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/sandboxops"
)

type sandboxLaunchAdapter struct {
	service *SandboxService
}

func (a sandboxLaunchAdapter) planner() sandboxops.Launcher {
	s := a.service
	return sandboxops.Launcher{
		Env: s.env, CredentialReferences: s.credentialReferences,
		SelectedCredential: s.selectedCredential, GitCredential: s.gitCredential,
		Project: s.project, ModelBinding: s.modelBinding,
		WorkDir: s.skills.WorkDir,
		SharedWorkDir: func() string {
			if s.shared == nil {
				return ""
			}
			return s.shared.WorkDir()
		},
		InstallCodex: func(backend models.AcpBackend, home, body string, env map[string]string) (string, string, error) {
			return s.codex.Install(backend, home, body, env)
		},
	}
}

func launchMCPInput(in []MCPServer) []sandbox.MCPServerSpec {
	if in == nil {
		return nil
	}
	out := make([]sandbox.MCPServerSpec, len(in))
	for i, server := range in {
		out[i] = sandbox.MCPServerSpec(server)
	}
	return out
}

func launchAgentInput(agent Agent) sandboxops.LaunchAgent {
	return sandboxops.LaunchAgent{
		Backend: agent.AcpBackend, ModelBinding: agent.ModelBinding,
		Env: agent.Env, CredentialBindings: agent.CredentialBindings,
		Capabilities: agent.Capabilities, MCP: launchMCPInput(agent.MCP),
		ConfigRoot: agent.Layout.ConfigRoot, WorkspaceDir: agent.Layout.WorkspaceDir,
	}
}

func (a sandboxLaunchAdapter) Prepare(profile, threadID, runID, sharedToken, name string, platform []sandbox.MCPServerSpec, agent Agent, extra agentContainerExtra) (*preparedAgentContainer, error) {
	prepared, err := a.planner().Prepare(sandboxops.LaunchRequest{
		Profile: profile, ThreadID: threadID, RunID: runID, SharedToken: sharedToken, Name: name,
		PlatformMCP: platform, Agent: launchAgentInput(agent), Repos: extra.Repos, Language: extra.Language,
		Recovering: extra.Recovering, InitialChatModel: extra.InitialChatModel,
		InitialChatReasoningEffort: extra.InitialChatReasoningEffort, InitialChatServiceTier: extra.InitialChatServiceTier,
		OnEnv: extra.OnEnv,
	})
	if err != nil {
		return nil, err
	}
	return &preparedAgentContainer{
		spec: prepared.Spec, specs: prepared.MCP, backend: prepared.Backend, modelFingerprint: prepared.ModelFingerprint,
		codexCredentialID: prepared.CodexCredentialID, codexVersion: prepared.CodexVersion,
	}, nil
}

func (a sandboxLaunchAdapter) CurrentBindings(agent Agent, repos []models.SessionRepo) (model, git string, err error) {
	return a.planner().CurrentBindings(sandboxops.LaunchAgent{
		Backend: agent.AcpBackend, ModelBinding: agent.ModelBinding,
	}, repos)
}

func (a sandboxLaunchAdapter) ReconnectMCP(servers []MCPServer, vars map[string]string) []sandbox.MCPServerSpec {
	return sandboxops.FilterAgentMCP(sandboxops.ResolveAgentMCP(launchMCPInput(servers), vars))
}
