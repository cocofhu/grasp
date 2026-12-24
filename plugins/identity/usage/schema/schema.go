// Package schema registers the token ledger tables with the composition root.
package schema

import "github.com/cocofhu/grasp/plugins/identity/usage/internal/store"

// Tables returns the ledger's database models for a fresh installation.
func Tables() []any {
	return []any{&store.TokenUsageEvent{}, &store.TokenUsageReport{}}
}
