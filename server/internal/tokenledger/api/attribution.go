package api

import "context"

// RunLookup supplies the existing run names at the point a report is committed.
type RunLookup interface {
	TokenAttribution(ctx context.Context, runID string) (workflowID, workflowName, title string)
}
