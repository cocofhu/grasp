package session

import (
	"fmt"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	conversationapi "github.com/cocofhu/grasp/internal/conversation/api"
	"github.com/cocofhu/grasp/internal/modelselection"
)

func (s *ConversationService) sessionAgent(row *conversationapi.Session) (agentapi.Agent, error) {
	if s.agents == nil {
		return agentapi.Agent{}, fmt.Errorf("conversation unavailable")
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
	return modelselection.SelectConfiguration(s.db, agent, chatConfigurationID(row))
}
