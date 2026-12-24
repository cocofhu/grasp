package references

import (
	"context"

	"github.com/cocofhu/grasp/kernel/i18n"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
)

// UseReferences sets the reference service shared with conversation history.
func (s *Service) UseReferences(m chatref.ReferenceService) { s.sources = m }

// ConversationReferenceReads reads a referenced session's saved conversation.
// Conversation history implements it.
type ConversationReferenceReads interface {
	ReadConversationReference(ctx context.Context, sessionID string, ref chatref.Reference, page message.ConversationHistoryRequest) (message.ConversationHistoryPage, error)
}

// ReferenceReader combines this service's pinned summaries with history's reads
// for the Conversation reference source.
func (s *Service) ReferenceReader(history ConversationReferenceReads) conversationapi.ReferenceReader {
	return conversationReferenceReader{ConversationReferenceReads: history, Service: s}
}

type conversationReferenceReader struct {
	ConversationReferenceReads
	*Service
}

// RenderInstructions uses the same budget and formatting as conversation history.
func (s *Service) RenderInstructions(l i18n.Tag, rows []turn.Instruction, budget int, refID string) string {
	return s.summary(l, rows, budget, refID)
}
