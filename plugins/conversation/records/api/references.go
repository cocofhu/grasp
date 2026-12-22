package api

import (
	"context"
	"time"

	"github.com/cocofhu/grasp/internal/conversationwire"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/kernel/registry"
)

// ReferenceCandidate is a session a user may reference. It never carries message text.
type ReferenceCandidate struct {
	ID           string
	Title        string
	Status       string
	LastActiveAt *time.Time
}

// ReferenceIndex finds the Conversations a user may reference and pins their
// snapshots. Another user's session answers like a missing one.
type ReferenceIndex interface {
	// ReferenceCandidates returns up to ReferencePageSize+1 sessions matched by
	// title, so callers can tell whether another page exists.
	ReferenceCandidates(ctx context.Context, userID, skipID, term string, page int) ([]ReferenceCandidate, error)
	ReferenceTarget(ctx context.Context, userID, id string) (ReferenceTarget, error)
	// PinnedReferenceAnchor is the last saved message and the message count of a session.
	PinnedReferenceAnchor(ctx context.Context, sessionID string) (anchor string, messages int, err error)
}

// ReferenceReader reads a referenced session's saved conversation for the
// Agent. Conversation history implements it.
type ReferenceReader interface {
	// ReadConversationReference reads the referenced session up to its pinned anchor
	// for read_reference. The reference's sender must still own the session.
	ReadConversationReference(ctx context.Context, sessionID string, ref conversationwire.Reference, page conversationwire.ConversationHistoryRequest) (conversationwire.ConversationHistoryPage, error)
	// ConversationReferenceSummary renders the saved user instructions of a pinned
	// session within budget runes. It is empty when they cannot be read.
	ConversationReferenceSummary(l lang.Tag, ref conversationwire.Reference, budget int) string
}

// References and ReferenceHistory are provided by the composition root before plugins load.
var (
	References       = registry.NewSlot[ReferenceIndex]("conversation references")
	ReferenceHistory = registry.NewSlot[ReferenceReader]("conversation reference history")
)
