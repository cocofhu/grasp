package session

import (
	"fmt"

	"github.com/cocofhu/grasp/internal/visitmodel"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"

	soloapi "github.com/cocofhu/grasp/internal/solo/api"
)

func (s *SoloService) sessionAgent(row *soloapi.Session) (agentapi.Agent, error) {
	if s.agents == nil {
		return agentapi.Agent{}, fmt.Errorf("solo unavailable")
	}
	agent, ok := s.agents.Get(row.AgentName)
	if !ok {
		return agentapi.Agent{}, agentNotFound(row.AgentName)
	}
	if s.sbx != nil {
		agent = s.sbx.EffectiveAgent(agent)
	} else {
		agent = s.agents.Effective(agent)
	}
	return visitmodel.SelectConfiguration(s.db, agent, chatConfigurationID(row))
}
