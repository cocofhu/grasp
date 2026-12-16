package soloflow

import (
	"context"
	"fmt"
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
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/record"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

// RouteRuntime changes the tool and reconnects to the existing guest.
type RouteRuntime interface {
	SwitchTool(context.Context, *sandbox.Sandbox, sandbox.Spec, []string) error
	Ready(context.Context, *sandbox.Sandbox) error
	Connect(context.Context, *sandbox.Sandbox, []sandbox.MCPServerSpec, lang.Tag) (*sandbox.ACPClient, error)
}

// RouteLaunch carries the model settings that belong to one switch attempt.
type RouteLaunch struct {
	Repos        []models.SessionRepo
	Language     lang.Tag
	Model        string
	Effort, Tier *string
}

// LiveRoute connects a switch to live state held by the shared resident owner.
type LiveRoute struct {
	Guest      func() *sandbox.Sandbox
	SetGuest   func(*sandbox.Sandbox)
	Applied    func() *agentapi.Agent
	Prepared   func() *sandboxapi.PreparedLaunch
	Remember   func(*sandboxapi.PreparedLaunch)
	Detach     func() *sandbox.ACPClient
	Install    func(*sandbox.ACPClient, *sandboxapi.PreparedLaunch, *agentapi.Agent, string)
	Restore    func(*sandbox.ACPClient)
	Invalidate func()
}

// ResidentRoutes prepares and applies a new model route without replacing a guest.
type ResidentRoutes struct {
	Records  *sandboxrecords.Records
	Routes   ResidentRouteRecords
	StaleGit error

	Gateway     func() *sandbox.Manager
	Operations  func() RouteRuntime
	Bindings    func(agentapi.Agent, []models.SessionRepo) (string, string, error)
	Begin       func(*sandboxrecord.Resident, string, bool) (*LiveRoute, func(), error)
	FindAgent   func(string) (agentapi.Agent, bool)
	Effective   func(agentapi.Agent) agentapi.Agent
	PlatformMCP func(*sandboxrecord.Resident) []sandbox.MCPServerSpec
	Prepare     func(*sandboxrecord.Resident, []sandbox.MCPServerSpec, agentapi.Agent, RouteLaunch) (*sandboxapi.PreparedLaunch, error)
	Activate    func(string, *models.AgentCapabilities, lang.Tag)
}

type gatewayRouteRuntime struct{ manager *sandbox.Manager }

func (o gatewayRouteRuntime) SwitchTool(ctx context.Context, sb *sandbox.Sandbox, spec sandbox.Spec, keys []string) error {
	return o.manager.SwitchTool(ctx, sb, spec, keys)
}

func (o gatewayRouteRuntime) Reprime(ctx context.Context, sb *sandbox.Sandbox, spec sandbox.Spec, keys []string) error {
	return o.manager.Reprime(ctx, sb, spec, keys)
}

func (gatewayRouteRuntime) Ready(ctx context.Context, sb *sandbox.Sandbox) error {
	return sandbox.WaitForACPReady(ctx, sb.Host, sb.Port, sb.Password, 120*time.Second)
}

func (gatewayRouteRuntime) Connect(ctx context.Context, sb *sandbox.Sandbox, specs []sandbox.MCPServerSpec, language lang.Tag) (*sandbox.ACPClient, error) {
	acp := sb.ACP(language).WithSession(sb.WorkspaceDir, runtime.MCPServersJSON(specs))
	if err := acp.Connect(ctx); err != nil {
		acp.Close()
		return nil, err
	}
	return acp, nil
}

func PlatformMCP(endpoint string, row *sandboxrecord.Resident) []sandbox.MCPServerSpec {
	base := strings.TrimRight(config.ResolveMCPAdvertise(endpoint), "/")
	if base == "" {
		return nil
	}
	return []sandbox.MCPServerSpec{{
		Name: agentcatalog.GraspToolMCP, URL: base + "/mcp/runs/" + url.PathEscape(row.RunID),
		Headers: map[string]string{"Authorization": "Bearer " + row.Token},
	}}
}

// AppliedAgent resolves the route the container actually uses. Current
// selection may already point at a later turn, so it must never be used here.
func (r ResidentRoutes) AppliedAgent(row *sandboxrecord.Resident, liveAgent *agentapi.Agent, agent agentapi.Agent) (agentapi.Agent, error) {
	configurationID := ""
	if liveAgent != nil && liveAgent.ModelBinding != nil {
		configurationID = liveAgent.ModelBinding.ConfigurationID
	} else {
		if session, err := r.Routes.load(row.ThreadID, row.ID); err == nil {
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
	return r.Routes.selectConfiguration(agent, configurationID)
}

// A rollback uses the last applied selection even when a newer next-turn
// choice is already stored. Its environment must not inherit that newer choice.
func (r ResidentRoutes) Align(ctx context.Context, id uint, agent agentapi.Agent, rollbackSelection *sandboxapi.RouteSelection) (bool, error) {
	row, err := r.Records.Get(id)
	if err != nil {
		return false, fmt.Errorf("sandbox not found")
	}
	if row.Purpose != models.SandboxPurposeSolo || row.Status != models.SandboxStatusRunning {
		return false, prompts.NewError(prompts.StatusRouteNotRunning, nil)
	}
	modelFingerprint, gitFingerprint, err := r.Bindings(agent, row.Repos)
	if err != nil {
		return false, err
	}
	// Model switching is not permission to refresh unrelated repository grants.
	if row.GitBindingsFingerprint != gitFingerprint {
		return false, r.StaleGit
	}
	live, release, err := r.Begin(row, modelFingerprint, false)
	if err != nil || live == nil {
		return false, err
	}
	defer release()

	profile, ok := r.FindAgent(row.Profile)
	if !ok {
		return false, prompts.NewError(prompts.StatusRouteAgentMissing, prompts.Args{"Agent": row.Profile})
	}
	session, err := r.Routes.load(row.ThreadID, row.ID)
	if err != nil {
		return false, prompts.NewError(prompts.StatusRouteSessionMismatch, nil)
	}
	previousKnown := true
	var previousAgent agentapi.Agent
	if applied := live.Applied(); applied != nil {
		// A removed/disabled old group must not prevent choosing a valid one.
		// The live snapshot records the environment that is actually running.
		previousAgent = *applied
	} else {
		previousAgent, err = r.AppliedAgent(row, live.Applied(), r.Effective(profile))
		if err != nil {
			// A valid new route can still recover a retained workspace after the
			// old group was removed. Its old secrets may no longer be resolvable,
			// in which case forward switching is allowed but rollback is not.
			previousAgent = r.Effective(profile)
			previousKnown = false
		}
	}
	if err := r.ensureRouteGuest(ctx, live, row, previousAgent); err != nil {
		return false, err
	}
	if agent.Layout.WorkspaceDir != "" && agent.Layout.WorkspaceDir != live.Guest().WorkspaceDir {
		return false, prompts.NewError(prompts.StatusRouteWorkdirMismatch, nil)
	}
	platformSpecs := r.PlatformMCP(row)
	selection := storedRouteSelection(session)
	if rollbackSelection != nil {
		selection = *rollbackSelection
	}
	extra := RouteLaunch{
		Repos: session.Repos, Language: session.Language(), Model: selection.ModelID,
		Effort: &selection.ReasoningEffort, Tier: &selection.ServiceTier,
	}
	selectedConfiguration := selection.ConfigurationID
	if selectedConfiguration == "" {
		if original := r.Effective(profile); original.ModelBinding != nil {
			selectedConfiguration = original.ModelBinding.ConfigurationID
		}
	}
	if agent.ModelBinding != nil && selectedConfiguration != agent.ModelBinding.ConfigurationID {
		// A choice made after this turn took its route snapshot belongs to a
		// later turn. Never boot that new model under this turn's older group.
		extra.Model = ""
		extra.Effort = nil
		extra.Tier = nil
	}
	prepared, err := r.Prepare(row, platformSpecs, agent, extra)
	if err != nil {
		return false, err
	}
	if sandbox.SpecFingerprint(sandbox.Spec{GitCredentials: prepared.Spec.GitCredentials}) != row.GitBindingsFingerprint {
		_ = os.RemoveAll(prepared.Spec.ConfigHome)
		return false, r.StaleGit
	}
	previous, rollbackAvailable := r.previousRoute(live, row, session, platformSpecs, previousAgent, previousKnown, extra)
	if rollbackSelection == nil {
		previous = preparedRouteSettings(previous, appliedRouteModel(session), session.AppliedReasoningEffort, session.AppliedServiceTier)
	}
	handoff := r.routeHandoff(r.routeRuntime(), row, live, agent, session.Language(), prepared, previous, rollbackAvailable)
	if err := handoff.Apply(ctx); err != nil {
		return false, err
	}
	return true, nil
}

func (r ResidentRoutes) routeRuntime() RouteRuntime {
	if ops := r.Operations(); ops != nil {
		return ops
	}
	return gatewayRouteRuntime{r.Gateway()}
}

func (r ResidentRoutes) routeHandoff(ops RouteRuntime, row *sandboxrecord.Resident, live *LiveRoute, agent agentapi.Agent, language lang.Tag, prepared, previous *sandboxapi.PreparedLaunch, rollbackAvailable bool) RouteHandoff {
	id := row.ID
	modelFingerprint := prepared.ModelFingerprint
	return RouteHandoff{
		Next:         RouteBundle{Language: language, Spec: prepared.Spec, Servers: prepared.MCP},
		Previous:     RouteBundle{Language: language, Spec: previous.Spec, Servers: previous.MCP},
		CanRestore:   rollbackAvailable,
		Sandbox:      live.Guest,
		SwitchTool:   ops.SwitchTool,
		Ready:        ops.Ready,
		Connect:      ops.Connect,
		MarkHandoff:  func() error { return r.Routes.markHandoff(id, row.ThreadID) },
		DetachClient: live.Detach,
		SaveRoute: func() error {
			sb := live.Guest()
			return r.Routes.saveRoute(id, row.ThreadID, modelFingerprint, sb.Host, sb.Port, string(language))
		},
		Install:       func(acp *sandbox.ACPClient) { live.Install(acp, prepared, &agent, modelFingerprint) },
		RestoreClient: live.Restore,
		RememberRestore: func() error {
			sb := live.Guest()
			return r.Records.RememberRouteEndpoint(id, sb.Host, sb.Port)
		},
		Invalidate: func() {
			live.Invalidate()
			r.Records.ClearRouteFingerprint(id)
		},
	}
}

func (r ResidentRoutes) ensureRouteGuest(ctx context.Context, live *LiveRoute, row *sandboxrecord.Resident, previousAgent agentapi.Agent) error {
	if live.Guest() != nil {
		return nil
	}
	if r.Gateway() == nil {
		return fmt.Errorf("sandbox manager unavailable")
	}
	attached, err := r.Gateway().Attach(ctx, row.Name)
	if err != nil {
		return fmt.Errorf("attach: %w", err)
	}
	attached.Password = row.Token
	if previousAgent.Layout.WorkspaceDir != "" {
		attached.WorkspaceDir = previousAgent.Layout.WorkspaceDir
	}
	attached.ConfigRoot = previousAgent.Layout.ConfigRoot
	live.SetGuest(attached)
	return nil
}

func (r ResidentRoutes) previousRoute(live *LiveRoute, row *sandboxrecord.Resident, session *models.SoloSession, servers []sandbox.MCPServerSpec, agent agentapi.Agent, known bool, launch RouteLaunch) (*sandboxapi.PreparedLaunch, bool) {
	if previous := live.Prepared(); previous != nil {
		return previous, true
	}
	if known {
		launch.Model = appliedRouteModel(session)
		launch.Effort = &session.AppliedReasoningEffort
		launch.Tier = &session.AppliedServiceTier
		previous, err := r.Prepare(row, servers, agent, launch)
		if previous != nil && err == nil {
			live.Remember(previous)
			return previous, true
		}
	}
	return &sandboxapi.PreparedLaunch{Spec: sandbox.Spec{ConfigRoot: live.Guest().ConfigRoot}}, false
}

func preparedRouteSettings(prepared *sandboxapi.PreparedLaunch, model, effort, tier string) *sandboxapi.PreparedLaunch {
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

func storedRouteSelection(row *models.SoloSession) sandboxapi.RouteSelection {
	configuration, model := row.InitialConfigurationID, row.InitialModelID
	if row.CurrentModelSet {
		configuration, model = row.CurrentConfigurationID, row.CurrentModelID
	}
	return sandboxapi.RouteSelection{
		ConfigurationID: strings.TrimSpace(configuration), ModelID: strings.TrimSpace(model),
		ReasoningEffort: row.CurrentReasoningEffort, ServiceTier: row.CurrentServiceTier,
	}
}

func appliedRouteModel(row *models.SoloSession) string {
	return modelrouting.AppliedOrInitialModelID(row.AppliedModelSet, row.AppliedModelID, row.InitialModelID)
}
