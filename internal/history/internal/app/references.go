package app

import (
	"context"

	"github.com/cocofhu/grasp/internal/conversationwire"
	refapi "github.com/cocofhu/grasp/internal/reference/api"
)

func (s *ConversationHistoryService) references() refapi.Module {
	if s.referenceSources != nil {
		return s.referenceSources
	}
	return refapi.Bind(nil)
}

// UseReferences sets the reference service shared with Conversation.
func (s *ConversationHistoryService) UseReferences(m refapi.Module) { s.referenceSources = m }

// ReadConversationReference reads a referenced Conversation for read_reference.
func (s *ConversationHistoryService) ReadConversationReference(ctx context.Context, sessionID string, ref conversationwire.Reference, page conversationwire.ConversationHistoryRequest) (conversationwire.ConversationHistoryPage, error) {
	return s.readAttachedConversation(ctx, refapi.ReadRequest{SessionID: sessionID, Reference: ref, Page: page})
}
