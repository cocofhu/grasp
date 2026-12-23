package app

import (
	"context"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
)

func (s *ConversationHistoryService) references() chatref.ReferenceService {
	if s.referenceSources != nil {
		return s.referenceSources
	}
	return chatref.BindReferences(nil)
}

// UseReferences sets the reference service shared with Conversation.
func (s *ConversationHistoryService) UseReferences(m chatref.ReferenceService) {
	s.referenceSources = m
}

// ReadConversationReference reads a referenced Conversation for read_reference.
func (s *ConversationHistoryService) ReadConversationReference(ctx context.Context, sessionID string, ref chatref.Reference, page messageapi.ConversationHistoryRequest) (messageapi.ConversationHistoryPage, error) {
	return s.readAttachedConversation(ctx, chatref.ReferenceReadRequest{SessionID: sessionID, Reference: ref, Page: page})
}
