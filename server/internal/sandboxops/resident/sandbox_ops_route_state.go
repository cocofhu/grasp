package resident

import (
	"fmt"
	"os"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/record"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/soloflow"
)

func (s *Service) residentRoutes(records *sandboxrecords.Records, routes soloflow.ResidentRouteRecords) soloflow.ResidentRoutes {
	return soloflow.ResidentRoutes{
		Records: records, Routes: routes, StaleGit: errStaleRepoBinding,
		Gateway: s.Manager, Operations: func() soloflow.RouteRuntime { return s.soloRouteRuntime },
		Bindings: s.currentBindingFingerprints, Begin: s.beginRoute, Effective: s.effectiveAgent,
		FindAgent: func(profile string) (agentapi.Agent, bool) { return s.skills.Get(profile) },
		Activate: func(runID string, capabilities *models.AgentCapabilities, language lang.Tag) {
			if s.soloScope != nil {
				s.soloScope.ActivateSolo(runID, capabilities.Clone(), language)
			}
		},
		PlatformMCP: func(row *sandboxrecord.Resident) []sandbox.MCPServerSpec {
			return soloflow.PlatformMCP(s.mcpEndpoint, row)
		},
		Prepare: func(row *sandboxrecord.Resident, mcp []sandbox.MCPServerSpec, agent agentapi.Agent, launch soloflow.RouteLaunch) (*sandboxapi.PreparedLaunch, error) {
			extra := agentContainerExtra{
				Resident: true, Repos: launch.Repos, Language: launch.Language, InitialChatModel: launch.Model,
				InitialChatReasoningEffort: launch.Effort, InitialChatServiceTier: launch.Tier,
			}
			return s.prepareAgentContainer(row.Profile, row.ThreadID, row.RunID, row.Token, row.Name, mcp, agent, extra)
		},
	}
}

func (s *Service) beginRoute(row *sandboxrecord.Resident, target string, changeAgent bool) (*soloflow.LiveRoute, func(), error) {
	id := row.ID
	s.mu.Lock()
	live := s.live[id]
	if live != nil && (live.busy || live.switching) {
		s.mu.Unlock()
		return nil, nil, fmt.Errorf("sandbox busy")
	}
	if !changeAgent && target == row.ModelBindingFingerprint {
		s.mu.Unlock()
		return nil, nil, nil
	}
	if live == nil {
		live = &liveSandbox{}
		s.live[id] = live
	}
	live.switching = true
	s.mu.Unlock()

	release := func() {
		s.mu.Lock()
		live.switching = false
		s.mu.Unlock()
	}
	return &soloflow.LiveRoute{
		Guest:    func() *sandbox.Sandbox { return live.sb },
		Applied:  func() *agentapi.Agent { return live.soloRouteAgent },
		Prepared: func() *sandboxapi.PreparedLaunch { return live.prepared },
		SetGuest: func(sb *sandbox.Sandbox) {
			s.mu.Lock()
			live.sb = sb
			s.mu.Unlock()
		},
		Remember: func(launch *sandboxapi.PreparedLaunch) {
			s.mu.Lock()
			live.prepared, live.home = launch, launch.Spec.ConfigHome
			s.mu.Unlock()
		},
		Detach: func() *sandbox.ACPClient {
			s.mu.Lock()
			client := live.acp
			live.acp = nil
			s.mu.Unlock()
			return client
		},
		Install: func(acp *sandbox.ACPClient, launch *sandboxapi.PreparedLaunch, agent *agentapi.Agent, fingerprint string) {
			oldHome := live.home
			s.mu.Lock()
			live.acp, live.prepared, live.home = acp, launch, launch.Spec.ConfigHome
			live.soloRouteAgent = agent
			live.modelBindingFingerprint = fingerprint
			live.gitBindingsFingerprint = sandbox.SpecFingerprint(sandbox.Spec{GitCredentials: launch.Spec.GitCredentials})
			s.mu.Unlock()
			s.codex.RegisterApplied(id, live.sb, launch.CodexCredentialID, launch.Backend, launch.Spec.ConfigRoot, launch.CodexVersion)
			if oldHome != "" && oldHome != live.home {
				_ = os.RemoveAll(oldHome)
			}
		},
		Restore: func(client *sandbox.ACPClient) {
			s.mu.Lock()
			live.acp = client
			s.mu.Unlock()
		},
		Invalidate: func() {
			s.mu.Lock()
			live.modelBindingFingerprint = ""
			s.mu.Unlock()
		},
	}, release, nil
}
