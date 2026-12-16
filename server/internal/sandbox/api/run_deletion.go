package api

import "context"

// RunDeletion retires session residents and removes historical sandbox records.
type RunDeletion interface {
	QueueWorkflowResidents(ctx context.Context, runIDs []string) ([]uint, error)
	DeleteRunSandboxLogs(ctx context.Context, runIDs []string) error
	DeleteRunSandboxRecords(ctx context.Context, runID string, retained []uint) error
}
