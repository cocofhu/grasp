package session

import (
	conversationapi "github.com/cocofhu/grasp/internal/conversation/api"
	conversation "github.com/cocofhu/grasp/internal/conversation/api/storage"
)

// SessionRecord reads the saved session after checking its owner.
func (s *ConversationService) SessionRecord(id, user string) (conversationapi.SessionRecord, error) {
	row, err := s.Require(id, user)
	if err != nil {
		return conversationapi.SessionRecord{}, err
	}
	return conversation.PresentSession(row), nil
}

// PreviewModelContext reads the saved route and available tiers from one session.
func (s *ConversationService) PreviewModelContext(id, user string) (conversationapi.SessionRecord, []string, error) {
	row, err := s.Require(id, user)
	if err != nil {
		return conversationapi.SessionRecord{}, nil, err
	}
	return conversation.PresentSession(row), s.ServiceTiers(row), nil
}

// SandboxResources keeps the artifact pin scoped to the owned conversation.
func (s *ConversationService) SandboxResources(id, user string) (conversationapi.SandboxResources, error) {
	row, err := s.Require(id, user)
	if err != nil {
		return conversationapi.SandboxResources{}, err
	}
	running, err := s.sessionSandboxRunning(row)
	if err != nil {
		return conversationapi.SandboxResources{}, err
	}
	return conversationapi.SandboxResources{
		SessionID: row.ID, Running: running, PreviewArtifact: row.PreviewArtifact,
	}, nil
}

// RenameSession changes the title and returns the resulting session view.
func (s *ConversationService) RenameSession(id, user, title string) (conversationapi.SessionRecord, error) {
	row, err := s.Rename(id, user, title)
	if err != nil {
		return conversationapi.SessionRecord{}, err
	}
	return conversation.PresentSession(row), nil
}

// MessagePage returns a bounded window of saved messages, oldest first.
func (s *ConversationService) MessagePage(id, user, before string, limit int) (conversationapi.MessagePage, error) {
	rows, more, err := s.ReadMessagePage(id, user, before, limit)
	if err != nil {
		return conversationapi.MessagePage{}, err
	}
	return conversationapi.MessagePage{Messages: conversation.PresentMessages(rows), HasMore: more}, nil
}
