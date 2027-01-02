package embedtest

import (
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	identitycodes "github.com/cocofhu/grasp/plugins/identity/api/errcodes"
	"github.com/cocofhu/grasp/plugins/page-harness/embed/api"
)

// RunEmbeddingContract checks the ticket and drawer behavior of a fresh store.
func RunEmbeddingContract(t *testing.T, open func(*testing.T) api.Embedding) {
	t.Helper()
	t.Run("scope_and_single_exchange", func(t *testing.T) { checkEmbedExchange(t, open(t)) })
	t.Run("invalid_scope", func(t *testing.T) { checkEmbedInvalidScope(t, open(t)) })
}

func checkEmbedExchange(t *testing.T, embedding api.Embedding) {
	t.Helper()
	ctx := t.Context()
	input := api.EmbedClaims{
		Kind: api.EmbedConversation, SessionID: " contract-session ",
		Username: " owner ", GraspOrigin: " https://grasp.test/ ",
		ExpiresAt: time.Unix(0, 0),
	}
	before := time.Now().Truncate(time.Microsecond)
	ticket, expiresAt, err := embedding.IssueTicket(ctx, input)
	after := time.Now()
	if err != nil || !secretShape(ticket) || expiresAt.Before(before.Add(ticketTTL)) || expiresAt.After(after.Add(ticketTTL)) {
		t.Fatalf("IssueTicket expiry %v, error %v", expiresAt, err)
	}
	expected := api.EmbedClaims{
		Kind: api.EmbedConversation, SessionID: "contract-session", Username: "owner",
		GraspOrigin: "https://grasp.test", ExpiresAt: expiresAt,
	}
	for range 2 {
		claims, found := embedding.PeekTicket(ctx, ticket)
		if !found || !sameEmbedClaims(claims, expected) {
			t.Fatalf("PeekTicket = %+v, found=%v, want %+v", claims, found, expected)
		}
	}

	before = time.Now().Truncate(time.Microsecond)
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
	requireEmbedError(t, err, http.StatusUnauthorized, identitycodes.EmbedTicketInvalid)
}

func checkEmbedInvalidScope(t *testing.T, embedding api.Embedding) {
	t.Helper()
	for _, claims := range []api.EmbedClaims{
		{Kind: api.EmbedConversation, SessionID: "session", GraspOrigin: "https://grasp.test"},
		{Kind: api.EmbedConversation, SessionID: " ", Username: "user", GraspOrigin: "https://grasp.test"},
		{Kind: api.EmbedConversation, SessionID: "session", Username: "user"},
	} {
		ticket, expiresAt, err := embedding.IssueTicket(t.Context(), claims)
		if ticket != "" || !expiresAt.IsZero() {
			t.Errorf("IssueTicket for invalid kind scope %s returned a credential", claims.Kind)
		}
		requireEmbedError(t, err, http.StatusInternalServerError, identitycodes.EmbedTicketFailed)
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
