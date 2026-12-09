package api

import "context"

// RunDeletion removes a run's preview issues and registered ports.
type RunDeletion interface {
	DeletePreviewRecordsForRun(ctx context.Context, runID string) error
}
