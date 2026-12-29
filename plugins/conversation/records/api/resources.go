package api

import (
	"context"

	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
)

// ArtifactPins provides the current chat and its explicit version pins.
type ArtifactPins interface {
	ChatGroup(ctx context.Context, id string) ([]Session, error)
	ArtifactParticipants(ctx context.Context, ids ...string) ([]Session, error)
	ArtifactReferences(ctx context.Context, sessionID, contextID string) (map[attachments.FileRef]string, error)
	ChatBinding(ctx context.Context, id string) (ChatBinding, error)
	SaveArtifactPin(ctx context.Context, chat ChatBinding, ref attachments.FileRef) error
}

// PreviewQueries exposes the visible chats for pagination and all retained
// chat IDs for cleanup. Both return parenthesized subqueries.
type PreviewQueries interface {
	PreviewSessions(ctx context.Context, owner, project, space string) clause.Expression
	RetainedSessionIDs(ctx context.Context) clause.Expression
}

// SandboxResources identifies the namespace of a Conversation's artifacts and preview.
type SandboxResources struct {
	SessionID       string
	Running         bool
	PreviewArtifact *attachments.FileRef
}
