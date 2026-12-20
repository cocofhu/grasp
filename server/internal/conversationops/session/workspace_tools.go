package session

import "github.com/cocofhu/grasp/internal/conversationops/handoff"

// WorkspaceTools binds handoff admission to this session runtime.
func (s *Service) WorkspaceTools() handoff.Executor {
	return handoff.Executor{
		Records: s.Records, Agents: s.agents, Projects: s.projects,
		Existing: s.existingSession, Reserve: s.reserveSession,
		Notify: func(id string) {
			if chat := s.lookup(id); chat != nil {
				chat.publish(string(ConversationEventWorkspaceChanged), map[string]any{})
			}
		},
	}
}
