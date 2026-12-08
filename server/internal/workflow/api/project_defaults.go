package api

import "context"

// ProjectDefaultsCleaner updates defaults in the project removal work unit.
type ProjectDefaultsCleaner interface {
	ClearProjectDefaults(ctx context.Context, projectID string) error
}
