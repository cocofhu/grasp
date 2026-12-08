package api

import "context"

// Removal exposes credential-owned operations for the account removal work unit.
type Removal interface {
	RequiresConnectionCleanup(ctx context.Context, credentialID string) (bool, error)
	Delete(ctx context.Context, credentialID string) error
}
