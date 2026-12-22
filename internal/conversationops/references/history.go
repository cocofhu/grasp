package references

import (
	"context"

	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/internal/conversationwire"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
	refapi "github.com/cocofhu/grasp/internal/reference/api"
)

// UseReferences sets the reference service shared with conversation history.
func (s *Service) UseReferences(m refapi.Module) { s.sources = m }

// ConversationReferenceReads reads a referenced session's saved conversation.
// Conversation history implements it.
type ConversationReferenceReads interface {
	ReadConversationReference(ctx context.Context, sessionID string, ref conversationwire.Reference, page conversationwire.ConversationHistoryRequest) (conversationwire.ConversationHistoryPage, error)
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

// ConversationReferenceSummary is the user-requirement brief of a pinned Conversation reference.
func (s *Service) ConversationReferenceSummary(l lang.Tag, ref conversationwire.Reference, budget int) string {
	if ref.Anchor == "" {
		return prompts.Text(l, prompts.ReferenceSessionEmpty, nil)
	}
	instructions, ok := s.records.ReadReferenceInstructions(ref.Target, ref.Anchor)
	if !ok {
		return ""
	}
	return s.summary(l, instructions, budget, ref.ID)
}
