// Package schema registers the share tables with the composition root.
package schema

import "github.com/cocofhu/grasp/internal/share/internal/store"

// Tables returns the share database models in migration order.
func Tables() []any {
	return []any{
		&store.GateShareLink{},
		&store.GateShareVisitorConversation{},
		&store.GateShareNonce{},
		&store.GateSharePreviewTicket{},
		&store.EmbedTicket{},
		&store.EmbedSession{},
	}
}
