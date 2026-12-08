package api

import "context"

// DefinitionDeletion removes a workflow's versions followed by its head.
type DefinitionDeletion interface {
	DeleteVersionsAndHead(ctx context.Context, workflowID string) error
}
