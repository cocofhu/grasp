package session

import (
	"context"

	"github.com/cocofhu/grasp/internal/conversationwire"
	"github.com/cocofhu/grasp/internal/history"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
	refapi "github.com/cocofhu/grasp/internal/reference/api"
	soloapi "github.com/cocofhu/grasp/internal/solo/api"
)

func (s *SoloService) references() refapi.Module {
	if s.referenceSources != nil {
		return s.referenceSources
	}
	return refapi.Bind(nil, refapi.Bindings{})
}

// UseReferences sets the reference service shared with conversation history.
func (s *SoloService) UseReferences(m refapi.Module) { s.referenceSources = m }

// SoloReferenceReads reads a referenced session's saved conversation.
// Conversation history implements it.
type SoloReferenceReads interface {
	ReadSoloReference(ctx context.Context, sessionID string, ref conversationwire.Reference, page conversationwire.ConversationHistoryRequest) (conversationwire.ConversationHistoryPage, error)
}

// ReferenceReader combines this service's pinned summaries with history's reads
// for the Solo reference source.
func (s *SoloService) ReferenceReader(history SoloReferenceReads) soloapi.ReferenceReader {
	return soloReferenceReader{SoloReferenceReads: history, solo: s}
}

type soloReferenceReader struct {
	SoloReferenceReads
	solo *SoloService
}

func (r soloReferenceReader) SoloReferenceSummary(l lang.Tag, ref conversationwire.Reference, budget int) string {
	return r.solo.SoloReferenceSummary(l, ref, budget)
}

// SoloReferenceSummary is the user-requirement brief of a pinned Solo reference.
func (s *SoloService) SoloReferenceSummary(l lang.Tag, ref conversationwire.Reference, budget int) string {
	if ref.Anchor == "" {
		return prompts.Text(l, prompts.ReferenceSessionEmpty, nil)
	}
	instructions, ok := s.ReadReferenceInstructions(ref.Target, ref.Anchor)
	if !ok {
		return ""
	}
	return history.ReferenceInstructions(l, instructions, budget, ref.ID)
}
