// Package onboarding assembles the first-install service.
package onboarding

import (
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	modelconfigapi "github.com/cocofhu/grasp/plugins/agent/modelconfig/api"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/plugins/agent/onboarding/api"
	"github.com/cocofhu/grasp/plugins/agent/onboarding/internal/app"
)

type Service = app.Service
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

var _ api.Onboarding = (*Service)(nil)
