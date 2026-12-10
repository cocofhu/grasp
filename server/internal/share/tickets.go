package share

import (
	"context"
	"net/http"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/share/api"
	links "github.com/cocofhu/grasp/internal/share/internal/links"
)

// The nonce and ticket stores keep their bound database context.
type nonces struct{ store *links.NonceStore }

func (n nonces) Issue(_ context.Context, tokenHash string) (string, error) {
	nonce, err := n.store.Issue(tokenHash)
	if err != nil {
		return nonce, apperr.Wrap(err, http.StatusInternalServerError, apperr.ShareNonceFailed, err.Error(), nil)
	}
	return nonce, nil
}

func (n nonces) Consume(_ context.Context, tokenHash, nonce string) bool {
	return n.store.Consume(tokenHash, nonce)
}

type tickets struct{ store *links.TicketStore }

func (t tickets) Issue(_ context.Context, tokenHash, runID, nodeID string, port int, purpose api.PreviewPurpose) (string, time.Time, error) {
	ticket, expiry, err := t.store.Issue(tokenHash, runID, nodeID, port, models.PreviewTicketPurpose(purpose))
	if err != nil {
		return ticket, expiry, apperr.Wrap(err, http.StatusInternalServerError, apperr.PreviewTicketFailed, err.Error(), nil)
	}
	return ticket, expiry, nil
}

func (t tickets) Lookup(_ context.Context, ticket string) (*api.PreviewTicket, bool) {
	claim, ok := t.store.Lookup(ticket)
	if !ok {
		return nil, false
	}
	return &api.PreviewTicket{
		TokenHash: claim.TokenHash, RunID: claim.RunID, NodeID: claim.NodeID, Port: claim.Port,
		Purpose: api.PreviewPurpose(claim.Purpose), ExpiresAt: claim.ExpiresAt,
	}, true
}

func (t tickets) Refresh(_ context.Context, ticket, tokenHash string) bool {
	return t.store.Refresh(ticket, tokenHash)
}

func (t tickets) InvalidateByTokenHash(_ context.Context, tokenHash string) {
	t.store.InvalidateByTokenHash(tokenHash)
}
