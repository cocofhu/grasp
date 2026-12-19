package session

import (
	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	conversationapi "github.com/cocofhu/grasp/internal/conversation/api"
	modelcatalog "github.com/cocofhu/grasp/internal/modelconfig/api/catalog"
	"github.com/cocofhu/grasp/internal/modelconfig/api/modelrouting"
)

func (s *ConversationService) serviceTiers(agent agentapi.Agent, modelID string) []string {
	if agent.ModelBinding == nil || agent.ModelBinding.Kind != modelrouting.BindingConfiguration {
		return []string{}
	}
	return modelcatalog.NewSelection(s.db).ConfiguredServiceTiers(agent.ModelBinding.ConfigurationID, modelID)
}

// ServiceTiers describes the session's next-turn model, including its
// selected model group. It does not inherit a previous tool's capability.
func (s *ConversationService) ServiceTiers(row *conversationapi.Session) []string {
	if row == nil {
		return []string{}
	}
	agent, err := s.sessionAgent(row)
	if err != nil {
		return []string{}
	}
	return s.serviceTiers(agent, chatModelID(row))
}
