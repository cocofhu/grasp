package references

import (
	"context"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
	agentloopmsg "github.com/cocofhu/grasp/plugins/agent-loop/messages"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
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

// ConversationReferenceSummary is the user-requirement brief of a pinned Conversation reference.
func (s *Service) ConversationReferenceSummary(l lang.Tag, ref chatref.Reference, budget int) string {
	if ref.Anchor == "" {
		return prompts.Text(l, agentloopmsg.ReferenceSessionEmpty, nil)
	}
	instructions, ok := s.records.ReadReferenceInstructions(ref.Target, ref.Anchor)
	if !ok {
		return ""
	}
	return s.summary(l, instructions, budget, ref.ID)
}
