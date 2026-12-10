// Package schema registers the token ledger tables with the composition root.
package schema

import "github.com/cocofhu/grasp/internal/tokenledger/internal/store"

// Tables returns the ledger's database models in migration order.
func Tables() []any {
	return []any{&store.TokenUsageEvent{}, &store.TokenUsageReport{}}
}
