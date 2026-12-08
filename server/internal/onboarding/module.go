// Package onboarding assembles the first-install and team provisioning services.
package onboarding

import (
	"github.com/cocofhu/grasp/internal/agentcatalog"
	modelconfigapi "github.com/cocofhu/grasp/internal/modelconfig/api"
	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/cocofhu/grasp/internal/onboarding/api"
	"github.com/cocofhu/grasp/internal/onboarding/internal/app"
	workspaceapi "github.com/cocofhu/grasp/internal/workspace/api"
)

type Service = app.Service
type TeamService = app.TeamService
type ModelSelection = app.ModelSelection

const (
	OnboardingWorkflowName   = app.OnboardingWorkflowName
	OnboardingWorkflowNameEN = app.OnboardingWorkflowNameEN
	OnboardingSoloAgentName  = app.OnboardingSoloAgentName
)

func NewModelSelection(configurations modelconfigapi.ConfigurationReader, resolve func(string, modelrouting.Binding) (modelrouting.Resolved, error)) *ModelSelection {
	return app.NewModelSelection(configurations, resolve)
}

func New(agents *agentcatalog.Service, shared *agentcatalog.Shared, workflows app.WorkflowBootstrap, input app.WorkflowBaselineInput, models *ModelSelection, projects app.Projects) *Service {
	return app.NewService(agents, shared, workflows, input, models, projects)
}

func NewTeam(workspace workspaceapi.ProfileReader, agents *agentcatalog.Service, models *ModelSelection) *TeamService {
	return app.NewTeamService(workspace, agents, models)
}

var (
	_ api.Onboarding = (*Service)(nil)
	_ api.Team       = (*TeamService)(nil)
)
