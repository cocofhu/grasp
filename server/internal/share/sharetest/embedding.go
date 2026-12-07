package sharetest

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/share/api"
)

const (
	ticketTTL     = time.Minute
	sessionTTL    = 12 * time.Hour
	sessionPrefix = "gse_"
)

type memoryEmbedding struct {
	mu       sync.Mutex
	next     uint64
	tickets  map[string]api.EmbedClaims
	sessions map[string]api.EmbedClaims
}

// NewEmbedding returns an in-memory drawer ticket and session store for tests.
func NewEmbedding() api.Embedding {
	return &memoryEmbedding{
		tickets:  make(map[string]api.EmbedClaims),
		sessions: make(map[string]api.EmbedClaims),
	}
}

func (e *memoryEmbedding) IssueTicket(_ context.Context, claims api.EmbedClaims) (string, time.Time, error) {
	claims.RunID = strings.TrimSpace(claims.RunID)
	claims.NodeID = strings.TrimSpace(claims.NodeID)
	claims.Username = strings.TrimSpace(claims.Username)
	claims.ShareTokenHash = strings.TrimSpace(claims.ShareTokenHash)
	claims.Lane = strings.TrimSpace(claims.Lane)
	claims.GraspOrigin = strings.TrimSpace(claims.GraspOrigin)
	if claims.RunID == "" || claims.NodeID == "" || claims.GraspOrigin == "" || !hasEmbedOwner(claims) {
		return "", time.Time{}, apperr.New(http.StatusInternalServerError, apperr.EmbedTicketFailed, "invalid embed claims", nil)
	}
	claims.GraspOrigin = strings.TrimRight(claims.GraspOrigin, "/")

	e.mu.Lock()
	defer e.mu.Unlock()
	e.next++
	ticket := fmt.Sprintf("%032x", e.next)
	claims.ExpiresAt = time.Now().Add(ticketTTL)
	e.tickets[ticket] = claims
	return ticket, claims.ExpiresAt, nil
}

func (e *memoryEmbedding) PeekTicket(_ context.Context, ticket string) (*api.EmbedClaims, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return lookupEmbedClaims(e.tickets, ticket, time.Now())
}

func (e *memoryEmbedding) ExchangeTicket(_ context.Context, ticket string) (*api.EmbedClaims, string, time.Time, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := time.Now()
	claims, ok := lookupEmbedClaims(e.tickets, ticket, now)
	if !ok {
		return nil, "", time.Time{}, apperr.New(http.StatusUnauthorized, apperr.EmbedTicketInvalid, "embed ticket spent", nil)
	}
	delete(e.tickets, strings.TrimSpace(ticket))
	e.next++
	token := fmt.Sprintf("%s%032x", sessionPrefix, e.next)
	session := *claims
	session.GraspOrigin = ""
	session.ExpiresAt = now.Add(sessionTTL)
	e.sessions[token] = session
	return claims, token, session.ExpiresAt, nil
}

func (e *memoryEmbedding) LookupSession(_ context.Context, token string) (*api.EmbedClaims, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return lookupEmbedClaims(e.sessions, token, time.Now())
}

func (e *memoryEmbedding) InvalidateShare(_ context.Context, tokenHashes ...string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, records := range []map[string]api.EmbedClaims{e.tickets, e.sessions} {
		for key, claims := range records {
			if slices.Contains(tokenHashes, claims.ShareTokenHash) {
				delete(records, key)
			}
		}
	}
}

func lookupEmbedClaims(records map[string]api.EmbedClaims, key string, now time.Time) (*api.EmbedClaims, bool) {
	claims, ok := records[strings.TrimSpace(key)]
	if !ok || !now.Before(claims.ExpiresAt) {
		return nil, false
	}
	return &claims, true
}

func hasEmbedOwner(claims api.EmbedClaims) bool {
	switch claims.Kind {
	case api.EmbedSession, api.EmbedSolo:
		return claims.Username != ""
	case api.EmbedShare, api.EmbedAppPreview:
		return claims.ShareTokenHash != ""
	default:
		return false
	}
}
