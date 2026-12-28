// Package schema registers the drawer tables with the composition root.
package schema

import "github.com/cocofhu/grasp/plugins/page-harness/embed/internal/store"

// Tables returns the drawer database models for a fresh installation.
func Tables() []any {
	return []any{
		&store.EmbedTicket{},
		&store.EmbedSession{},
	}
}
