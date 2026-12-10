// Package share assembles the approval, preview, visitor and embed contracts.
package share

import (
	"github.com/cocofhu/grasp/internal/share/api"
	links "github.com/cocofhu/grasp/internal/share/internal/links"
	"gorm.io/gorm"
)

type RunReaders = links.RunReaders
type AuditEntry = links.AuditEntry
type AuditSink = links.AuditSink

type Module struct {
	links     *links.Service
	embedding api.Embedding
	nonces    api.Nonces
	tickets   api.Tickets
}

func New(db *gorm.DB, readers RunReaders, audit AuditSink) *Module {
	service := links.NewService(db, readers, audit)
	embedding := EmbeddingFor(db)
	service.SetEmbedLookup(func(token string) (links.EmbedRef, bool) {
		claims, ok := embedding.LookupSession(db.Statement.Context, token)
		if !ok || (claims.Kind != api.EmbedSession && claims.Kind != api.EmbedShare) {
			return links.EmbedRef{}, false
		}
		ref := links.EmbedRef{RunID: claims.RunID, NodeID: claims.NodeID, ExpiresAt: claims.ExpiresAt}
		if claims.Kind == api.EmbedShare {
			ref.ShareTokenHash = claims.ShareTokenHash
		}
		return ref, true
	})
	return &Module{links: service, embedding: embedding, nonces: nonces{links.NewNonceStore(db)}, tickets: tickets{links.NewTicketStore(db)}}
}

func (m *Module) Links() *api.Links { return newLinkAPI(m.links) }

func (m *Module) Embedding() api.Embedding { return m.embedding }

func (m *Module) Nonces() api.Nonces { return m.nonces }

func (m *Module) Tickets() api.Tickets { return m.tickets }

func (m *Module) SetInvalidationHook(hook func(tokenHashes []string)) {
	m.links.SetInvalidationHook(hook)
}
