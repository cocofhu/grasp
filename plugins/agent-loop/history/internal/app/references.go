package app

import (
	"context"

	"github.com/cocofhu/grasp/internal/conversationwire"
)

func (s *ConversationHistoryService) references() conversationwire.ReferenceService {
	if s.referenceSources != nil {
		return s.referenceSources
	}
	return conversationwire.BindReferences(nil)
}

// UseReferences sets the reference service shared with Conversation.
func (s *ConversationHistoryService) UseReferences(m conversationwire.ReferenceService) {
	s.referenceSources = m
}

// ReadConversationReference reads a referenced Conversation for read_reference.
func (s *ConversationHistoryService) ReadConversationReference(ctx context.Context, sessionID string, ref conversationwire.Reference, page conversationwire.ConversationHistoryRequest) (conversationwire.ConversationHistoryPage, error) {
	return s.readAttachedConversation(ctx, conversationwire.ReferenceReadRequest{SessionID: sessionID, Reference: ref, Page: page})
}
