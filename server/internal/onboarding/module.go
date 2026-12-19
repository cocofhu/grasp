// Package onboarding assembles the first-install and team provisioning services.
package onboarding

import (
	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	installationapi "github.com/cocofhu/grasp/internal/installation/api"
	modelconfigapi "github.com/cocofhu/grasp/internal/modelconfig/api"
	"github.com/cocofhu/grasp/internal/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/internal/onboarding/api"
	"github.com/cocofhu/grasp/internal/onboarding/internal/app"
)

type Service = app.Service
type TeamService = app.TeamService
type ModelSelection = app.ModelSelection

const (
	DefaultAgentName = app.DefaultAgentName
)

func NewModelSelection(configurations modelconfigapi.ConfigurationReader, resolve func(string, modelrouting.AgentBinding) (modelrouting.Resolved, error)) *ModelSelection {
	return app.NewModelSelection(configurations, resolve)
}

func New(agents agentapi.Provisioning, shared agentapi.SharedSettings, models *ModelSelection) *Service {
	return app.NewService(agents, shared, models)
}

func NewTeam(installation installationapi.ProfileReader, agents agentapi.Provisioning, models *ModelSelection) *TeamService {
	return app.NewTeamService(installation, agents, models)
}

var (
	_ api.Onboarding = (*Service)(nil)
	_ api.Team       = (*TeamService)(nil)
)
