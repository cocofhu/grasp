package soloflow

import (
	"context"
	"os"
	"strings"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/record"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

type agentRouteRuntime interface {
	RouteRuntime
	Reprime(context.Context, *sandbox.Sandbox, sandbox.Spec, []string) error
}

// UseAgent replaces the Agent in a resident the caller has locked against
// recovery and admission. Switching profiles always reconfigures the guest,
// including when both profiles use the same coding tool and model.
func (r ResidentRoutes) UseAgent(ctx context.Context, id uint, target string, language lang.Tag) (bool, error) {
	row, err := r.Records.Get(id)
	if err != nil || row.Purpose != models.SandboxPurposeSolo {
		return false, prompts.NewError(prompts.StatusRouteNotRunning, nil)
	}
	target = strings.TrimSpace(target)
	if target == row.Profile {
		return false, nil
	}
	if row.Status != models.SandboxStatusRunning {
		return false, prompts.NewError(prompts.StatusRouteNotRunning, nil)
	}
	next, ok := r.FindAgent(target)
	if !ok {
		return false, prompts.NewError(prompts.StatusRouteAgentMissing, prompts.Args{"Agent": target})
	}
	next = r.Effective(next)
	live, release, err := r.Begin(row, "", true)
	if err != nil || live == nil {
		return false, err
	}
	defer release()

	session, err := r.Routes.load(row.ThreadID, row.ID)
	if err != nil || session.AgentName != row.Profile || session.Status != models.SoloStatusRunning {
		return false, prompts.NewError(prompts.StatusRouteSessionMismatch, nil)
	}
	previous, err := r.previousResidentAgent(row, live)
	if err != nil {
		return false, err
	}
	if err := r.ensureRouteGuest(ctx, live, row, previous); err != nil {
		return false, err
	}
	if next.Layout.WorkspaceDir != "" && next.Layout.WorkspaceDir != live.Guest().WorkspaceDir {
		return false, prompts.NewError(prompts.StatusRouteWorkdirMismatch, nil)
	}

	servers := r.PlatformMCP(row)
	launch := RouteLaunch{Repos: session.Repos, Language: session.Language()}
	rollback, available := r.previousRoute(live, row, session, servers, previous, true, launch)
	if !available {
		return false, prompts.NewError(prompts.StatusRouteAgentRestoreMissing, nil)
	}
	rollback = preparedRouteSettings(rollback, appliedRouteModel(session), session.AppliedReasoningEffort, session.AppliedServiceTier)
	nextRow := *row
	nextRow.Profile = next.Name
	launch.Language = language
	prepared, err := r.Prepare(&nextRow, servers, next, launch)
	if err != nil {
		return false, err
	}
	return r.switchResidentAgent(ctx, row, live, next, language, session.Language(), prepared, rollback)
}

func (r ResidentRoutes) previousResidentAgent(row *sandboxrecord.Resident, live *LiveRoute) (agentapi.Agent, error) {
	if applied := live.Applied(); applied != nil {
		return *applied, nil
	}
	previous, found := r.FindAgent(row.Profile)
	if !found {
		return agentapi.Agent{}, prompts.NewError(prompts.StatusRouteAgentRestoreMissing, nil)
	}
	return r.AppliedAgent(row, nil, r.Effective(previous))
}

func (r ResidentRoutes) switchResidentAgent(ctx context.Context, row *sandboxrecord.Resident, live *LiveRoute, next agentapi.Agent, language, previousLanguage lang.Tag, prepared, rollback *sandboxapi.PreparedLaunch) (bool, error) {
	ops, ok := r.routeRuntime().(agentRouteRuntime)
	if !ok {
		_ = os.RemoveAll(prepared.Spec.ConfigHome)
		return false, prompts.NewError(prompts.StatusRouteAgentUnavailable, nil)
	}
	r.Routes.change = &sandboxapi.SoloAgentRoute{
		From: row.Profile, To: next.Name,
		GitFingerprint: sandbox.SpecFingerprint(sandbox.Spec{GitCredentials: prepared.Spec.GitCredentials}),
	}
	handoff := r.routeHandoff(ops, row, live, next, language, prepared, rollback, true)
	handoff.Previous.Language = previousLanguage
	handoff.SwitchTool = ops.Reprime
	if err := handoff.Apply(ctx); err != nil {
		return false, err
	}
	if r.Activate != nil {
		r.Activate(row.RunID, next.Capabilities, language)
	}
	return true, nil
}
