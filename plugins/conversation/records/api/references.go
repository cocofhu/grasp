package api

import (
	"context"
	"errors"
	"time"

	"github.com/cocofhu/grasp/kernel/i18n"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
)

// ErrReferenceTargetNotFound also covers sessions outside the caller's scope.
var ErrReferenceTargetNotFound = errors.New("reference target not found")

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
	// title and optionally restricted to the supplied session IDs.
	ReferenceCandidates(ctx context.Context, userID, skipID, term string, page int, targets ...string) ([]ReferenceCandidate, error)
	ReferenceTarget(ctx context.Context, userID, id string) (ReferenceTarget, error)
	// PinnedReferenceAnchor is the last saved message and the message count of a session.
	PinnedReferenceAnchor(ctx context.Context, sessionID string) (anchor string, messages int, err error)
}

// ReferenceReader reads a referenced session's saved conversation for the
// Agent. Conversation history implements it.
type ReferenceReader interface {
	// ReadConversationReference reads the referenced session up to its pinned anchor
	// for read_reference. The reference's sender must still own the session.
	ReadConversationReference(ctx context.Context, sessionID string, ref chatref.Reference, page message.ConversationHistoryRequest) (message.ConversationHistoryPage, error)
	ReadReferenceInstructions(targetID, anchorID string) ([]turn.Instruction, bool)
	RenderInstructions(l i18n.Tag, rows []turn.Instruction, budget int, refID string) string
}
