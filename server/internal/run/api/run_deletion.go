package api

import "context"

// RunDeletion supplies the Run-owned operations in the run removal transaction.
type RunDeletion interface {
	RequireTerminalForDeletion(ctx context.Context, runID string) error
	DeleteStatesAndVariablesForRun(ctx context.Context, runID string) error
	DeleteGatesConversationsAndReferencesForRun(ctx context.Context, runID string) error
	LockWorkspaceOwner(ctx context.Context, runID string) error
	DeleteRunRow(ctx context.Context, runID string) error
}
