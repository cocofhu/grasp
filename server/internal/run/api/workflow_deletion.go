package api

import "context"

// WorkflowRunDeletion owns the run lookup and run records in workflow deletion.
type WorkflowRunDeletion interface {
	RunIDsForWorkflow(ctx context.Context, workflowID string) ([]string, error)
	DeleteStatesAndVariables(ctx context.Context, runIDs []string) error
	DeleteGatesAndConversations(ctx context.Context, runIDs []string) error
	DeleteRunsForWorkflow(ctx context.Context, workflowID string) error
}
