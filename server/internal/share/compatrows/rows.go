// Package compatrows binds existing callers to the share rows during relocation.
package compatrows

import rows "github.com/cocofhu/grasp/internal/share/internal/store"

type GateShareLink = rows.GateShareLink
type GateShareVisitorConversation = rows.GateShareVisitorConversation
type GateShareNonce = rows.GateShareNonce
type GateSharePreviewTicket = rows.GateSharePreviewTicket
type EmbedTicket = rows.EmbedTicket
type EmbedSession = rows.EmbedSession

func Tables() []any {
	return []any{
		&rows.GateShareLink{},
		&rows.GateShareVisitorConversation{},
		&rows.GateShareNonce{},
		&rows.GateSharePreviewTicket{},
		&rows.EmbedTicket{},
		&rows.EmbedSession{},
	}
}
