package sharetest

import (
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/share/api"
)

// RunEmbeddingContract checks the ticket and drawer behavior of a fresh store.
func RunEmbeddingContract(t *testing.T, open func(*testing.T) api.Embedding) {
	t.Helper()
	t.Run("scope_and_single_exchange", func(t *testing.T) { checkEmbedExchange(t, open(t)) })
	t.Run("invalid_scope", func(t *testing.T) { checkEmbedInvalidScope(t, open(t)) })
	t.Run("invalidation_is_scoped_to_share", func(t *testing.T) { checkEmbedInvalidation(t, open(t)) })
}

func checkEmbedExchange(t *testing.T, embedding api.Embedding) {
	t.Helper()
	ctx := t.Context()
	input := api.EmbedClaims{
		Kind: api.EmbedShare, RunID: " contract-run ", NodeID: " contract-node ",
		ShareTokenHash: " contract-share ", Lane: " contract-lane ", GraspOrigin: " https://grasp.test/ ",
		ExpiresAt: time.Unix(0, 0),
	}
	before := time.Now()
	ticket, expiresAt, err := embedding.IssueTicket(ctx, input)
	after := time.Now()
	if err != nil || !secretShape(ticket) || expiresAt.Before(before.Add(ticketTTL)) || expiresAt.After(after.Add(ticketTTL)) {
		t.Fatalf("IssueTicket expiry %v, error %v", expiresAt, err)
	}
	expected := api.EmbedClaims{
		Kind: api.EmbedShare, RunID: "contract-run", NodeID: "contract-node", ShareTokenHash: "contract-share",
		Lane: "contract-lane", GraspOrigin: "https://grasp.test", ExpiresAt: expiresAt,
	}
	for range 2 {
		claims, found := embedding.PeekTicket(ctx, ticket)
		if !found || !sameEmbedClaims(claims, expected) {
			t.Fatalf("PeekTicket = %+v, found=%v, want %+v", claims, found, expected)
		}
	}

	before = time.Now()
	claims, token, sessionExpiry, err := embedding.ExchangeTicket(ctx, ticket)
	after = time.Now()
	secret, prefixed := strings.CutPrefix(token, sessionPrefix)
	if err != nil || !sameEmbedClaims(claims, expected) || !prefixed || !secretShape(secret) ||
		sessionExpiry.Before(before.Add(sessionTTL)) || sessionExpiry.After(after.Add(sessionTTL)) {
		t.Fatalf("ExchangeTicket claims %+v, session expiry %v, error %v", claims, sessionExpiry, err)
	}
	expected.GraspOrigin, expected.ExpiresAt = "", sessionExpiry
	session, found := embedding.LookupSession(ctx, token)
	if !found || !sameEmbedClaims(session, expected) {
		t.Errorf("LookupSession = %+v, found=%v, want %+v", session, found, expected)
	}
	if consumed, found := embedding.PeekTicket(ctx, ticket); consumed != nil || found {
		t.Error("redeemed ticket remains visible")
	}
	claims, token, expiry, err := embedding.ExchangeTicket(ctx, ticket)
	if claims != nil || token != "" || !expiry.IsZero() {
		t.Error("redeemed ticket yielded another session")
	}
	requireEmbedError(t, err, http.StatusUnauthorized, apperr.EmbedTicketInvalid)
}

func checkEmbedInvalidScope(t *testing.T, embedding api.Embedding) {
	t.Helper()
	for _, claims := range []api.EmbedClaims{
		{Kind: api.EmbedSession, RunID: "run", NodeID: "node", ShareTokenHash: "hash", GraspOrigin: "https://grasp.test"},
		{Kind: api.EmbedSolo, RunID: "run", NodeID: "node", GraspOrigin: "https://grasp.test"},
		{Kind: api.EmbedShare, RunID: "run", NodeID: "node", Username: "user", GraspOrigin: "https://grasp.test"},
		{Kind: api.EmbedAppPreview, RunID: "run", NodeID: "node", ShareTokenHash: "hash"},
	} {
		ticket, expiresAt, err := embedding.IssueTicket(t.Context(), claims)
		if ticket != "" || !expiresAt.IsZero() {
			t.Errorf("IssueTicket for invalid kind scope %s returned a credential", claims.Kind)
		}
		requireEmbedError(t, err, http.StatusInternalServerError, apperr.EmbedTicketFailed)
	}
}

func checkEmbedInvalidation(t *testing.T, embedding api.Embedding) {
	t.Helper()
	ctx := t.Context()
	issue := func(kind api.EmbedKind, hash, username string) (pending, active string) {
		t.Helper()
		claims := api.EmbedClaims{
			Kind: kind, RunID: "run", NodeID: "node", ShareTokenHash: hash, Username: username,
			GraspOrigin: "https://grasp.test",
		}
		pending, _, err := embedding.IssueTicket(ctx, claims)
		if err != nil {
			t.Fatal(err)
		}
		redeemable, _, err := embedding.IssueTicket(ctx, claims)
		if err != nil {
			t.Fatal(err)
		}
		_, active, _, err = embedding.ExchangeTicket(ctx, redeemable)
		if err != nil {
			t.Fatal(err)
		}
		return pending, active
	}

	shareTicket, shareSession := issue(api.EmbedShare, "share-hash", "")
	appTicket, appSession := issue(api.EmbedAppPreview, "app-hash", "")
	userTicket, userSession := issue(api.EmbedSession, "", "user")
	soloTicket, soloSession := issue(api.EmbedSolo, "", "user")

	embedding.InvalidateShare(ctx, "share-hash")
	if claims, found := embedding.PeekTicket(ctx, shareTicket); claims != nil || found {
		t.Error("revoked share still has a pending ticket")
	}
	if claims, found := embedding.LookupSession(ctx, shareSession); claims != nil || found {
		t.Error("revoked share still has a drawer session")
	}
	for _, other := range []struct {
		ticket, token string
		kind          api.EmbedKind
	}{
		{appTicket, appSession, api.EmbedAppPreview},
		{userTicket, userSession, api.EmbedSession},
		{soloTicket, soloSession, api.EmbedSolo},
	} {
		pending, ticketFound := embedding.PeekTicket(ctx, other.ticket)
		active, sessionFound := embedding.LookupSession(ctx, other.token)
		if !ticketFound || pending == nil || pending.Kind != other.kind || !sessionFound || active == nil || active.Kind != other.kind {
			t.Errorf("revoking the share affected credentials of kind %s", other.kind)
		}
	}
}

func secretShape(secret string) bool {
	_, err := hex.DecodeString(secret)
	return len(secret) == 32 && err == nil
}

func sameEmbedClaims(got *api.EmbedClaims, want api.EmbedClaims) bool {
	if got == nil || !got.ExpiresAt.Equal(want.ExpiresAt) {
		return false
	}
	want.ExpiresAt = got.ExpiresAt
	return *got == want
}

func requireEmbedError(t *testing.T, err error, status int, code apperr.Code) {
	t.Helper()
	var failure *apperr.Error
	if !errors.As(err, &failure) || failure.Status != status || failure.Code != code {
		t.Fatalf("error = %v, want HTTP %d and %s", err, status, code)
	}
}
