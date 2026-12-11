package resident

import (
	"context"

	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"

	"github.com/cocofhu/grasp/internal/clicatalog"
	"github.com/cocofhu/grasp/internal/models"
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
		CredentialKeys:     s.credentialKeys,
		SelectedCredential: s.selectedCredential, GitCredential: s.gitCredential,
		Project: s.project, ModelBinding: s.modelBinding,
		WorkDir:       s.skills.WorkDir,
		SharedWorkDir: a.sharedWorkDir,
		InstallCodex: func(backend clicatalog.Backend, home, body string, env map[string]string) (string, string, error) {
			return s.codex.Install(backend, home, body, env)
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

func (a sandboxLaunchAdapter) Prepare(profile, threadID, runID, sharedToken, name string, platform []sandbox.MCPServerSpec, agent agentapi.Agent, extra agentContainerExtra) (*sandboxapi.PreparedLaunch, error) {
	var runEnv []models.EnvEntry
	if env := a.service.soloResident.workflowEnv; extra.Resident && env != nil && runID != "" {
		var err error
		runEnv, err = env(context.Background(), runID)
		if err != nil {
			return nil, err
		}
	}
	return a.planner().Prepare(sandboxops.LaunchRequest{
		Profile: profile, ThreadID: threadID, RunID: runID, SharedToken: sharedToken, Name: name,
		PlatformMCP: platform, Agent: launchAgentInput(agent), Repos: extra.Repos, Language: extra.Language,
		Recovering: extra.Recovering, InitialChatModel: extra.InitialChatModel,
		InitialChatReasoningEffort: extra.InitialChatReasoningEffort, InitialChatServiceTier: extra.InitialChatServiceTier,
		OnEnv: extra.OnEnv, RunEnv: runEnv,
	})
}

func (a sandboxLaunchAdapter) CurrentBindings(agent agentapi.Agent, repos []models.SessionRepo) (model, git string, err error) {
	return a.planner().CurrentBindings(sandboxops.LaunchAgent{
		Backend: agent.AcpBackend, ModelBinding: agent.ModelBinding,
	}, repos)
}

func (a sandboxLaunchAdapter) CreateResident(ctx context.Context, spec sandbox.Spec, mcp []sandbox.MCPServerSpec, initializeWorkspace func(context.Context, *sandbox.Sandbox)) (*sandbox.Sandbox, *sandbox.ACPClient, error) {
	return sandboxops.CreateResident(ctx, a.service.mgr, spec, mcp, initializeWorkspace)
}

func (a sandboxLaunchAdapter) ReconnectResident(ctx context.Context, target residentReconnectTarget) (*sandbox.Sandbox, *sandbox.ACPClient, error) {
	s := a.service
	return sandboxops.ReconnectResident(ctx, s.mgr, sandboxops.ReconnectRequest{
		ID: target.ID, Name: target.Name, Password: target.Password, Agent: launchAgentInput(target.Agent),
		NotRunning: target.NotRunning, PlatformMCP: target.PlatformMCP, Language: target.Language,
		CredentialReferences: s.credentialReferences,
		WorkDir:              func() string { return s.skills.WorkDir(target.Profile) },
		SharedWorkDir:        a.sharedWorkDir,
	})
}
