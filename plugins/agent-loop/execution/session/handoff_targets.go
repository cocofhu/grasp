package session

import (
	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
)

func (s *Service) validHandoffRoute(row *conversationapi.Session) bool {
	_, err := s.initialRoute(row.AgentName, handoffRoute(row))
	return err == nil
}

func handoffRoute(row *conversationapi.Session) conversationopsapi.CreateInput {
	return conversationopsapi.CreateInput{
		AgentName: row.AgentName, SpaceID: row.SpaceID,
		InitialConfigurationID: row.CurrentConfigurationID, InitialModelID: row.CurrentModelID,
		ReasoningEffort: row.CurrentReasoningEffort, ServiceTier: row.CurrentServiceTier,
	}
}
