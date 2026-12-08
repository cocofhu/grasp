package api

import "context"

// RunDeletion removes the sandbox rows and retained logs for a run.
type RunDeletion interface {
	DeleteRunSandboxRecords(ctx context.Context, runID string) error
}
