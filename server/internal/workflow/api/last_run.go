package api

import (
	"context"
	"time"
)

// LastRunRecorder updates the workflow in the Run start work unit.
type LastRunRecorder interface {
	TouchLastRun(ctx context.Context, workflowID string, at time.Time) error
}
