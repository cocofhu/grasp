package api

import "context"

type DeleteInput struct {
	// Deleting a task must confirm every workspace and conversation affected.
	ExpectedSpaceIDs   []string `json:"expectedSpaceIds,omitzero"`
	ExpectedSessionIDs []string `json:"expectedSessionIds,omitzero"`
	DeleteTask         bool     `json:"deleteTask,omitempty"`
	DeleteSessions     bool     `json:"deleteSessions,omitempty"`
}

// RemovalPreview includes every conversation in the task or selected isolated workspace.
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
