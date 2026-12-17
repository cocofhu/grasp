package session

import (
	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/modelconfig"
	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/cocofhu/grasp/internal/models"
)

func (s *SoloService) serviceTiers(agent agentapi.Agent, modelID string) []string {
	if agent.ModelBinding == nil || agent.ModelBinding.Kind != modelrouting.BindingConfiguration {
		return []string{}
	}
	return modelconfig.NewSelection(s.db).ConfiguredServiceTiers(agent.ModelBinding.ConfigurationID, modelID)
}

// ServiceTiers describes the session's next-turn model, including its
// selected model group. It does not inherit a previous tool's capability.
func (s *SoloService) ServiceTiers(row *models.SoloSession) []string {
	if row == nil {
		return []string{}
	}
	agent, err := s.sessionAgent(row)
	if err != nil {
		return []string{}
	}
	return s.serviceTiers(agent, chatModelID(row))
}
