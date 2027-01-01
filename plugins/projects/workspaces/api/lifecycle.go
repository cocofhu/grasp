package api

import "context"

type DeleteInput struct {
	// Deleting a task must confirm every workspace and conversation affected.
	ExpectedSpaceIDs   []string `json:"expectedSpaceIds,omitzero"`
	ExpectedSessionIDs []string `json:"expectedSessionIds,omitzero"`
	DeleteTask         bool     `json:"deleteTask,omitempty"`
	CloseSessions      bool     `json:"closeSessions,omitempty"`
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

// RemovalScope selects conversations within one owner's project. Only
// permanent project deletion includes sessions without a workspace row.
// SpaceIDs always identifies the actual workspaces for archive cleanup.
type RemovalScope struct {
	SpaceIDs     []string
	WholeProject bool
}

// WorkspaceSessions is provided by the conversation owner.
type WorkspaceSessions interface {
	PreviewWorkspaceSessions(ctx context.Context, user, projectID string, scope RemovalScope) ([]RemovalSession, error)
	// CloseWorkspaceSessions drains only a confirmed set, outside database locks.
	CloseWorkspaceSessions(ctx context.Context, user, projectID string, scope RemovalScope, expectedSessionIDs []string) error
	CheckWorkspaceSessions(ctx context.Context, user, projectID string, scope RemovalScope) error
	RetireWorkspaceSessions(ctx context.Context, user, projectID string, scope RemovalScope, deleteSessions bool) error
}
