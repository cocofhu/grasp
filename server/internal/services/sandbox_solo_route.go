package services

import (
	"context"
	"fmt"
	"github.com/cocofhu/grasp/internal/visitmodel"
	"maps"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/agentcatalog"
	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/internal/runtime"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/soloflow"
	"gorm.io/gorm"
)

type liveSoloRouteOps struct{ manager *sandbox.Manager }

func (o liveSoloRouteOps) SwitchTool(ctx context.Context, sb *sandbox.Sandbox, spec sandbox.Spec, keys []string) error {
	return o.manager.SwitchTool(ctx, sb, spec, keys)
}

func (liveSoloRouteOps) Ready(ctx context.Context, sb *sandbox.Sandbox) error {
	return sandbox.WaitForACPReady(ctx, sb.Host, sb.Port, sb.Password, 120*time.Second)
}

func (liveSoloRouteOps) Connect(ctx context.Context, sb *sandbox.Sandbox, specs []sandbox.MCPServerSpec, language lang.Tag) (*sandbox.ACPClient, error) {
	acp := sb.ACP(language).WithSession(sb.WorkspaceDir, runtime.MCPServersJSON(specs))
	if err := acp.Connect(ctx); err != nil {
		acp.Close()
		return nil, err
	}
	return acp, nil
}

func (s *SandboxService) soloPlatformSpecs(row *sandboxapi.Resident) []sandbox.MCPServerSpec {
	base := strings.TrimRight(config.ResolveMCPAdvertise(s.mcpEndpoint), "/")
	if base == "" {
		return nil
	}
	return []sandbox.MCPServerSpec{{
		Name: agentcatalog.GraspToolMCP, URL: base + "/mcp/runs/" + url.PathEscape(row.RunID),
		Headers: map[string]string{"Authorization": "Bearer " + row.Token},
	}}
}

// appliedSoloAgent resolves the route the container actually uses. Current
// selection may already point at a later turn, so it must never be used here.
func (s *SandboxService) appliedSoloAgent(row *sandboxapi.Resident, ls *liveSandbox, agent agentapi.Agent) (agentapi.Agent, error) {
	configurationID := ""
	if ls != nil && ls.soloRouteAgent != nil && ls.soloRouteAgent.ModelBinding != nil {
		configurationID = ls.soloRouteAgent.ModelBinding.ConfigurationID
	} else {
		var session models.SoloSession
		if s.db.Where("id = ? AND sandbox_id = ?", row.ThreadID, row.ID).First(&session).Error == nil {
			configurationID = session.AppliedConfigurationID
			if configurationID == "" {
				configurationID = session.InitialConfigurationID
			}
		}
	}
	if agent.ModelBinding != nil && (configurationID == "" || configurationID == agent.ModelBinding.ConfigurationID) {
		agent.ModelBinding = &modelrouting.Binding{Kind: modelrouting.BindingConfiguration, ConfigurationID: agent.ModelBinding.ConfigurationID}
		return agent, nil
	}
	return visitmodel.SelectConfiguration(s.db, agent, configurationID)
}

// AlignSoloModelRoute replaces only the running coding tool and its config.
// It retains the sandbox, repository files, pending filesystem changes and MCP
// namespace. It is deliberately separate from Solo.Restart, which reclones.
func (s *SandboxService) AlignSoloModelRoute(ctx context.Context, id uint, agent agentapi.Agent) (bool, error) {
	return s.alignSoloModelRoute(ctx, id, agent, nil)
}

// A rollback uses the last applied selection even when a newer next-turn
// choice is already stored. Its environment must not inherit that newer choice.
func (s *SandboxService) alignSoloModelRoute(ctx context.Context, id uint, agent agentapi.Agent, rollbackSelection *models.SoloSession) (bool, error) {
	row, err := sandboxrecords.NewRecords(s.db).Get(id)
	if err != nil {
		return false, fmt.Errorf("sandbox not found")
	}
	if row.Purpose != models.SandboxPurposeSolo || row.Status != models.SandboxStatusRunning {
		return false, prompts.NewError(prompts.StatusRouteNotRunning, nil)
	}
	modelFingerprint, gitFingerprint, err := s.currentBindingFingerprints(agent, row.Repos)
	if err != nil {
		return false, err
	}
	// Model switching is not permission to refresh unrelated repository grants.
	if row.GitBindingsFingerprint != gitFingerprint {
		return false, errStaleRepoBinding
	}
	s.mu.Lock()
	ls := s.live[id]
	if ls != nil && (ls.busy || ls.switching) {
		s.mu.Unlock()
		return false, fmt.Errorf("sandbox busy")
	}
	if modelFingerprint == row.ModelBindingFingerprint {
		s.mu.Unlock()
		return false, nil
	}
	if ls == nil {
		ls = &liveSandbox{}
		s.live[id] = ls
	}
	ls.switching = true
	s.mu.Unlock()
	defer func() { s.mu.Lock(); ls.switching = false; s.mu.Unlock() }()

	profile, ok := s.skills.Get(row.Profile)
	if !ok {
		return false, prompts.NewError(prompts.StatusRouteAgentMissing, prompts.Args{"Agent": row.Profile})
	}
	var session models.SoloSession
	if err := s.db.Where("id = ? AND sandbox_id = ?", row.ThreadID, row.ID).First(&session).Error; err != nil {
		return false, prompts.NewError(prompts.StatusRouteSessionMismatch, nil)
	}
	previousKnown := true
	var previousAgent agentapi.Agent
	if ls.soloRouteAgent != nil {
		// A removed/disabled old group must not prevent choosing a valid one.
		// The live snapshot records the environment that is actually running.
		previousAgent = *ls.soloRouteAgent
	} else {
		previousAgent, err = s.appliedSoloAgent(row, ls, s.effectiveAgent(profile))
		if err != nil {
			// A valid new route can still recover a retained workspace after the
			// old group was removed. Its old secrets may no longer be resolvable,
			// in which case forward switching is allowed but rollback is not.
			previousAgent = s.effectiveAgent(profile)
			previousKnown = false
		}
	}
	if ls.sb == nil {
		if s.mgr == nil {
			return false, fmt.Errorf("sandbox manager unavailable")
		}
		attached, attachErr := s.mgr.Attach(ctx, row.Name)
		err = attachErr
		if err != nil {
			return false, fmt.Errorf("attach: %w", err)
		}
		attached.Password = row.Token
		if previousAgent.Layout.WorkspaceDir != "" {
			attached.WorkspaceDir = previousAgent.Layout.WorkspaceDir
		}
		attached.ConfigRoot = previousAgent.Layout.ConfigRoot
		s.mu.Lock()
		ls.sb = attached
		s.mu.Unlock()
	}
	if agent.Layout.WorkspaceDir != "" && agent.Layout.WorkspaceDir != ls.sb.WorkspaceDir {
		return false, prompts.NewError(prompts.StatusRouteWorkdirMismatch, nil)
	}
	platformSpecs := s.soloPlatformSpecs(row)
	selection := &session
	if rollbackSelection != nil {
		selection = rollbackSelection
	}
	extra := agentContainerExtra{Resident: true, Repos: session.Repos, Language: session.Language(), InitialChatModel: chatModelID(selection), InitialChatReasoningEffort: &selection.CurrentReasoningEffort, InitialChatServiceTier: &selection.CurrentServiceTier}
	selectedConfiguration := chatConfigurationID(selection)
	if selectedConfiguration == "" {
		if original := s.effectiveAgent(profile); original.ModelBinding != nil {
			selectedConfiguration = original.ModelBinding.ConfigurationID
		}
	}
	if agent.ModelBinding != nil && selectedConfiguration != agent.ModelBinding.ConfigurationID {
		// A choice made after this turn took its route snapshot belongs to a
		// later turn. Never boot that new model under this turn's older group.
		extra.InitialChatModel = ""
		extra.InitialChatReasoningEffort = nil
		extra.InitialChatServiceTier = nil
	}
	prepared, err := s.prepareAgentContainer(row.Profile, row.ThreadID, row.RunID, row.Token, row.Name, platformSpecs, agent, extra)
	if err != nil {
		return false, err
	}
	if gitBindingsFingerprint(prepared.Spec.GitCredentials) != row.GitBindingsFingerprint {
		_ = os.RemoveAll(prepared.Spec.ConfigHome)
		return false, errStaleRepoBinding
	}
	modelFingerprint = prepared.ModelFingerprint
	rollbackAvailable := true
	previous := ls.prepared
	if previous == nil {
		if previousKnown {
			extra.InitialChatModel = appliedChatModelID(&session)
			extra.InitialChatReasoningEffort = &session.AppliedReasoningEffort
			extra.InitialChatServiceTier = &session.AppliedServiceTier
			previous, err = s.prepareAgentContainer(row.Profile, row.ThreadID, row.RunID, row.Token, row.Name, platformSpecs, previousAgent, extra)
		}
		if previous == nil || err != nil {
			rollbackAvailable = false
			previous = &sandboxapi.PreparedLaunch{Spec: sandbox.Spec{ConfigRoot: ls.sb.ConfigRoot}}
		} else {
			// Retain a reconstructed rollback bundle for the live sandbox.
			s.mu.Lock()
			ls.prepared = previous
			ls.home = previous.Spec.ConfigHome
			s.mu.Unlock()
		}
	}
	if rollbackSelection == nil {
		previous = soloPreparedSettings(previous, appliedChatModelID(&session), session.AppliedReasoningEffort, session.AppliedServiceTier)
	}
	ops := s.soloRouteRuntime
	if ops == nil {
		ops = liveSoloRouteOps{s.mgr}
	}
	handoff := soloflow.RouteHandoff{
		Next:       soloflow.RouteBundle{Spec: prepared.Spec, Servers: prepared.MCP},
		Previous:   soloflow.RouteBundle{Spec: previous.Spec, Servers: previous.MCP},
		CanRestore: rollbackAvailable,
		Language:   func() lang.Tag { return session.Language() },
		Sandbox:    func() *sandbox.Sandbox { return ls.sb },
		SwitchTool: ops.SwitchTool,
		Ready:      ops.Ready,
		Connect:    ops.Connect,
		MarkHandoff: func() error {
			return s.db.Model(&models.SoloSession{}).Where("id = ? AND sandbox_id = ?", row.ThreadID, id).Update("model_context_pending", true).Error
		},
		DetachClient: func() *sandbox.ACPClient {
			s.mu.Lock()
			closing := ls.acp
			ls.acp = nil
			s.mu.Unlock()
			return closing
		},
		SaveRoute: func() error {
			return s.saveSoloRoute(id, row.ThreadID, modelFingerprint, ls.sb)
		},
		Install: func(acp *sandbox.ACPClient) {
			oldHome := ls.home
			s.mu.Lock()
			ls.acp, ls.prepared, ls.home = acp, prepared, prepared.Spec.ConfigHome
			ls.soloRouteAgent = &agent
			ls.modelBindingFingerprint = modelFingerprint
			s.mu.Unlock()
			s.codex.RegisterApplied(id, ls.sb, prepared.CodexCredentialID, prepared.Backend, prepared.Spec.ConfigRoot, prepared.CodexVersion)
			if oldHome != "" && oldHome != ls.home {
				_ = os.RemoveAll(oldHome)
			}
		},
		RestoreClient: func(restored *sandbox.ACPClient) {
			s.mu.Lock()
			ls.acp = restored
			s.mu.Unlock()
		},
		RememberRestore: func() error { return s.rememberSoloEndpoint(id, ls.sb) },
		Invalidate:      func() { s.invalidateSoloRoute(id, ls) },
	}
	if err := handoff.Apply(ctx); err != nil {
		return false, err
	}
	return true, nil
}

func (s *SandboxService) saveSoloRoute(id uint, threadID, modelFingerprint string, sb *sandbox.Sandbox) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&models.Sandbox{}).Where("id = ?", id).Updates(map[string]any{"model_binding_fingerprint": modelFingerprint, "host": sb.Host, "acp_port": sb.Port}).Error; err != nil {
			return err
		}
		return tx.Model(&models.SoloSession{}).Where("id = ? AND sandbox_id = ?", threadID, id).Update("model_context_pending", true).Error
	})
}

func (s *SandboxService) rememberSoloEndpoint(id uint, sb *sandbox.Sandbox) error {
	return s.db.Model(&models.Sandbox{}).Where("id = ?", id).Updates(map[string]any{"host": sb.Host, "acp_port": sb.Port}).Error
}

func soloPreparedSettings(prepared *sandboxapi.PreparedLaunch, model, effort, tier string) *sandboxapi.PreparedLaunch {
	out := *prepared
	out.Spec.Env = maps.Clone(prepared.Spec.Env)
	if out.Spec.Env == nil {
		out.Spec.Env = map[string]string{}
	}
	if model == "" {
		delete(out.Spec.Env, runtime.EnvInitialChatModel)
	} else {
		out.Spec.Env[runtime.EnvInitialChatModel] = model
	}
	if effort == "" {
		delete(out.Spec.Env, runtime.EnvACPBridgeReasoningEffort)
	} else {
		out.Spec.Env[runtime.EnvACPBridgeReasoningEffort] = effort
	}
	out.Spec.Env[runtime.EnvACPBridgeServiceTier] = runtime.ServiceTierEnv(tier)
	return &out
}

// An incomplete rollback leaves the actual tool uncertain. Force the next
// attempt to re-apply a complete route rather than trusting its old fingerprint.
func (s *SandboxService) invalidateSoloRoute(id uint, ls *liveSandbox) {
	s.mu.Lock()
	ls.modelBindingFingerprint = ""
	s.mu.Unlock()
	_ = s.db.Model(&models.Sandbox{}).Where("id = ?", id).Update("model_binding_fingerprint", "").Error
}
