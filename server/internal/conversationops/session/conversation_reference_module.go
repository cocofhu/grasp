package session

import (
	"context"

	conversationapi "github.com/cocofhu/grasp/internal/conversation/api"
	"github.com/cocofhu/grasp/internal/conversationwire"
	"github.com/cocofhu/grasp/internal/history"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
	refapi "github.com/cocofhu/grasp/internal/reference/api"
)

func (s *ConversationService) references() refapi.Module {
	if s.referenceSources != nil {
		return s.referenceSources
	}
	return refapi.Bind(nil)
}

// UseReferences sets the reference service shared with conversation history.
func (s *ConversationService) UseReferences(m refapi.Module) { s.referenceSources = m }

// ConversationReferenceReads reads a referenced session's saved conversation.
// Conversation history implements it.
type ConversationReferenceReads interface {
	ReadConversationReference(ctx context.Context, sessionID string, ref conversationwire.Reference, page conversationwire.ConversationHistoryRequest) (conversationwire.ConversationHistoryPage, error)
}

// ReferenceReader combines this service's pinned summaries with history's reads
// for the Conversation reference source.
func (s *ConversationService) ReferenceReader(history ConversationReferenceReads) conversationapi.ReferenceReader {
	return conversationReferenceReader{ConversationReferenceReads: history, conversation: s}
}

type conversationReferenceReader struct {
	ConversationReferenceReads
	conversation *ConversationService
}

func (r conversationReferenceReader) ConversationReferenceSummary(l lang.Tag, ref conversationwire.Reference, budget int) string {
	return r.conversation.ConversationReferenceSummary(l, ref, budget)
}

// ConversationReferenceSummary is the user-requirement brief of a pinned Conversation reference.
func (s *ConversationService) ConversationReferenceSummary(l lang.Tag, ref conversationwire.Reference, budget int) string {
	if ref.Anchor == "" {
		return prompts.Text(l, prompts.ReferenceSessionEmpty, nil)
	}
	instructions, ok := s.ReadReferenceInstructions(ref.Target, ref.Anchor)
	if !ok {
		return ""
	}
	return history.ReferenceInstructions(l, instructions, budget, ref.ID)
}
