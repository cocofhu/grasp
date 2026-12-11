package share

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/share/api"
	"github.com/cocofhu/grasp/internal/share/internal/embed"
	"gorm.io/gorm"
)

const (
	EmbedTicketTTL   = embed.TicketTTL
	EmbedSessionTTL  = embed.SessionTTL
	DrawerSessionTTL = embed.DrawerSessionTTL
)

// IsEmbedSessionToken reports whether token has the drawer bearer shape.
func IsEmbedSessionToken(token string) bool { return embed.IsSessionToken(token) }

// ValidEmbedTicketShape reports whether ticket has the one-shot ticket shape.
func ValidEmbedTicketShape(ticket string) bool { return embed.ValidTicketShape(ticket) }

// ErrEmbedTicketSpent identifies an invalid or already exchanged ticket.
var ErrEmbedTicketSpent = embed.ErrTicketSpent

type embedding struct {
	store *embed.Store
}

// EmbeddingFor binds drawer tickets and sessions to the supplied database.
// Operations keep the database context established by the existing store.
func EmbeddingFor(db *gorm.DB) api.Embedding {
	return embedding{store: embed.NewStore(db)}
}

func (e embedding) IssueTicket(_ context.Context, claims api.EmbedClaims) (string, time.Time, error) {
	ticket, expiresAt, err := e.store.IssueTicket(embed.Claims{
		Kind:           models.EmbedKind(claims.Kind),
		RunID:          claims.RunID,
		NodeID:         claims.NodeID,
		Username:       claims.Username,
		ShareTokenHash: claims.ShareTokenHash,
		Lane:           claims.Lane,
		GraspOrigin:    claims.GraspOrigin,
		ExpiresAt:      claims.ExpiresAt,
	})
	return ticket, expiresAt, embeddingError(err, http.StatusInternalServerError, apperr.EmbedTicketFailed)
}

func (e embedding) PeekTicket(_ context.Context, ticket string) (*api.EmbedClaims, bool) {
	claims, ok := e.store.PeekTicket(ticket)
	return apiEmbedClaims(claims), ok
}

func (e embedding) ExchangeTicket(_ context.Context, ticket string) (*api.EmbedClaims, string, time.Time, error) {
	claims, token, expiresAt, err := e.store.ExchangeTicket(ticket)
	if errors.Is(err, embed.ErrTicketSpent) {
		return nil, token, expiresAt, embeddingError(err, http.StatusUnauthorized, apperr.EmbedTicketInvalid)
	}
	return apiEmbedClaims(claims), token, expiresAt, embeddingError(err, http.StatusInternalServerError, apperr.EmbedSessionFailed)
}

func (e embedding) LookupSession(_ context.Context, token string) (*api.EmbedClaims, bool) {
	claims, ok := e.store.LookupSession(token)
	return apiEmbedClaims(claims), ok
}

func (e embedding) InvalidateShare(_ context.Context, tokenHashes ...string) {
	e.store.InvalidateShare(tokenHashes...)
}

func apiEmbedClaims(claims *embed.Claims) *api.EmbedClaims {
	if claims == nil {
		return nil
	}
	return &api.EmbedClaims{
		Kind:           api.EmbedKind(claims.Kind),
		RunID:          claims.RunID,
		NodeID:         claims.NodeID,
		Username:       claims.Username,
		ShareTokenHash: claims.ShareTokenHash,
		Lane:           claims.Lane,
		GraspOrigin:    claims.GraspOrigin,
		ExpiresAt:      claims.ExpiresAt,
	}
}

func embeddingError(err error, status int, code apperr.Code) error {
	if err == nil {
		return nil
	}
	return apperr.Wrap(err, status, code, err.Error(), nil)
}
