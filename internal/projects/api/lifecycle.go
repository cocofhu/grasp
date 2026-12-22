package api

import "context"

// VisibilityInput requires an explicit decision, including when showing a space.
type VisibilityInput struct {
	Hidden *bool `json:"hidden"`
}

// DeleteInput defaults to preserving both descendants and chat history.
type DeleteInput struct {
	// Cascading removal requires the workspace and every descendant ID.
	// Permanent chat removal requires every affected chat ID, even if
	// the caller is confirming an empty list.
	ExpectedSpaceIDs   []string `json:"expectedSpaceIds,omitzero"`
	ExpectedSessionIDs []string `json:"expectedSessionIds,omitzero"`
	DeleteChildren     bool     `json:"deleteChildren,omitempty"`
	DeleteSessions     bool     `json:"deleteSessions,omitempty"`
}

// RemovalPreview includes every conversation in the workspace subtree.
type RemovalPreview struct {
	Sessions []RemovalSession `json:"sessions"`
}

type RemovalSession struct {
	ID      string `json:"id"`
	SpaceID string `json:"spaceId"`
	Title   string `json:"title"`
}

// WorkspaceSessions is provided by the conversation owner. All operations
// are scoped to exactly the selected spaces within the authenticated project.
type WorkspaceSessions interface {
	PreviewWorkspaceSessions(ctx context.Context, user, projectID string, spaceIDs []string) ([]RemovalSession, error)
	CheckWorkspaceSessions(ctx context.Context, user, projectID string, spaceIDs []string) error
	RetireWorkspaceSessions(ctx context.Context, user, projectID string, spaceIDs []string, deleteSessions bool) error
}
