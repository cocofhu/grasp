package services

import (
	"context"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"

	"github.com/cocofhu/grasp/internal/chatcmd"
	"github.com/cocofhu/grasp/internal/lang"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/sandboxops"
	ledgerapi "github.com/cocofhu/grasp/internal/tokenledger/api"
)

// NewSandboxGuest binds preview chats to the existing sandbox state and ledger.
func NewSandboxGuest(s *SandboxService) *sandboxops.Guest {
	return sandboxops.NewGuest(s.mgr, sandboxops.GuestPorts{
		ACPConnection: s.acpConnection,
		FindAgent:     s.findGuestAgent,
		LiveConfig:    s.guestLiveConfig,
		Language: func(target sandboxapi.GuestTarget) lang.Tag {
			return s.agentLanguage(sandboxapi.AgentLanguageScope{
				Solo: target.Solo, ThreadID: target.ThreadID, RunID: target.RunID, NodeID: target.NodeID,
			})
		},
		ModelSettings: s.ChatModelSettings,
		RecordTurn: func(ctx context.Context, target sandboxapi.GuestTarget, runID, nodeID string, result *sandbox.ChatResult, err error) {
			recordTurnUsage(ctx, s.ledger, previewGuestUsage(target, runID, nodeID), result, err)
		},
	})
}

func (s *SandboxService) findGuestAgent(profile string) (sandboxops.GuestAgent, bool) {
	if s.skills == nil {
		return sandboxops.GuestAgent{}, false
	}
	agent, ok := s.skills.Get(profile)
	if !ok {
		return sandboxops.GuestAgent{}, false
	}
	return sandboxops.GuestAgent{
		WorkspaceDir: agent.Layout.WorkspaceDir,
		Backend:      agent.AcpBackend,
		ConfiguredSkills: func() []string {
			return chatcmd.SkillNames(agentapi.FilePaths(s.effectiveAgent(agent).Files))
		},
		ConfigRoot: func() string {
			return s.effectiveAgent(agent).Layout.ConfigRoot
		},
	}, true
}

// previewGuestUsage attributes the turn to the preview's Solo session or workflow node.
func previewGuestUsage(target sandboxapi.GuestTarget, runID, nodeID string) ledgerapi.Entry {
	if target.Solo {
		return sandboxChatUsage(target.ThreadID, target.ID)
	}
	return ledgerapi.Entry{
		Source: ledgerapi.SourceWorkflow, Phase: ledgerapi.PhaseInteractive,
		RunID: runID, NodeID: nodeID, SandboxID: target.ID,
	}
}
