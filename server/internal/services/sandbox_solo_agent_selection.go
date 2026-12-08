package services

import (
	"fmt"

	"github.com/cocofhu/grasp/internal/models"
)

func (s *SoloService) sessionAgent(row *models.SoloSession) (Agent, error) {
	if s.agents == nil {
		return Agent{}, fmt.Errorf("solo unavailable")
	}
	agent, ok := s.agents.Get(row.AgentName)
	if !ok {
		return Agent{}, agentNotFound(row.AgentName)
	}
	if s.sbx != nil {
		agent = s.sbx.effectiveAgent(agent)
	} else {
		agent = s.agents.Effective(agent)
	}
	return selectSoloConfiguration(s.db, agent, chatConfigurationID(row))
}

func (s *SoloService) defaultConfigurationID(name string) string {
	if s.agents == nil {
		return ""
	}
	agent, ok := s.agents.Get(name)
	if !ok {
		return ""
	}
	if s.sbx != nil {
		agent = s.sbx.effectiveAgent(agent)
	} else {
		agent = s.agents.Effective(agent)
	}
	if agent.ModelBinding == nil {
		return ""
	}
	return agent.ModelBinding.ConfigurationID
}
