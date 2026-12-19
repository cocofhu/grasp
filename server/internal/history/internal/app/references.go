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
	return refapi.Bind(nil, refapi.Bindings{})
}

// UseReferences sets the reference service shared with Solo.
func (s *ConversationHistoryService) UseReferences(m refapi.Module) { s.referenceSources = m }

// ReadSoloReference reads a referenced Solo session for read_reference.
func (s *ConversationHistoryService) ReadSoloReference(ctx context.Context, sessionID string, ref conversationwire.Reference, page conversationwire.ConversationHistoryRequest) (conversationwire.ConversationHistoryPage, error) {
	return s.readAttachedSolo(ctx, refapi.ReadRequest{SessionID: sessionID, Reference: ref, Page: page})
}
