package session

import (
	modelcatalog "github.com/cocofhu/grasp/internal/modelconfig/api/catalog"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/modelconfig/api/modelrouting"

	soloapi "github.com/cocofhu/grasp/internal/solo/api"
)

func (s *SoloService) serviceTiers(agent agentapi.Agent, modelID string) []string {
	if agent.ModelBinding == nil || agent.ModelBinding.Kind != modelrouting.BindingConfiguration {
		return []string{}
	}
	return modelcatalog.NewSelection(s.db).ConfiguredServiceTiers(agent.ModelBinding.ConfigurationID, modelID)
}

// ServiceTiers describes the session's next-turn model, including its
// selected model group. It does not inherit a previous tool's capability.
func (s *SoloService) ServiceTiers(row *soloapi.Session) []string {
	if row == nil {
		return []string{}
	}
	agent, err := s.sessionAgent(row)
	if err != nil {
		return []string{}
	}
	return s.serviceTiers(agent, chatModelID(row))
}
