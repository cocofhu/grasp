package chatref

import (
	"time"

	"github.com/cocofhu/grasp/plugins/code-hosting/api/gitref"
)

// ReferenceErrorDeleted marks a reference whose target was deleted before
// the turn ran.
const ReferenceErrorDeleted = "deleted"

// Reference is one context the user explicitly attached to a turn.
// Conversation entries pin a snapshot of another session owned by the same user;
// artifact entries pin a revision. GitHub entries are links the Agent reads with gh.
type Reference struct {
	ID     string        `json:"id"`
	Kind   ReferenceKind `json:"kind"`
	Target string        `json:"target"`
	// Title is resolved by the server and kept after the target is deleted.
	Title string `json:"title"`
	URL   string `json:"url,omitempty"`
	// Anchor is the last message of a referenced session or the revision of a referenced artifact.
	Anchor   string `json:"anchor,omitempty"`
	Messages int    `json:"messages,omitempty"`
	// State is the GitHub state at send time, for display only.
	State     gitref.ReferenceState `json:"state,omitempty"`
	Access    ReferenceAccess       `json:"access,omitempty"`
	Error     string                `json:"error,omitempty"`
	CreatedAt time.Time             `json:"createdAt"`
	// UserID is resolved from the owning session on the server.
	UserID string `json:"-"`
}
