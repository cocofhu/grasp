// Package schema registers the share tables with the composition root.
package schema

import "github.com/cocofhu/grasp/internal/share/internal/store"

// Tables returns the share database models for a fresh installation.
func Tables() []any {
	return []any{
		&store.EmbedTicket{},
		&store.EmbedSession{},
	}
}
