package embed

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	embedapi "github.com/cocofhu/grasp/plugins/page-harness/embed/api"
	"github.com/cocofhu/grasp/plugins/page-harness/embed/internal/store"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&store.EmbedTicket{}, &store.EmbedSession{}); err != nil {
		t.Fatal(err)
	}
	return NewStore(db)
}

func sessionClaims() embedapi.EmbedClaims {
	return embedapi.EmbedClaims{
		Kind:        embedapi.EmbedConversation,
		SessionID:   "session-1",
		Username:    "admin",
		GraspOrigin: "http://grasp.example/",
	}
}

func TestTicketPeekRedeemOnce(t *testing.T) {
	s := newTestStore(t)
	ticket, exp, err := s.IssueTicket(t.Context(), sessionClaims())
	if err != nil {
		t.Fatal(err)
	}
	if !ValidTicketShape(ticket) || time.Until(exp) > TicketTTL || time.Until(exp) <= 0 {
		t.Fatalf("ticket=%q exp=%v", ticket, exp)
	}
	peek, ok := s.PeekTicket(t.Context(), ticket)
	if !ok || peek.GraspOrigin != "http://grasp.example" || peek.SessionID != "session-1" {
		t.Fatalf("peek ok=%v %+v", ok, peek)
	}
	if _, ok := s.PeekTicket(t.Context(), ticket); !ok {
		t.Fatal("peek must not consume")
	}
	got, token, _, err := s.ExchangeTicket(t.Context(), ticket)
	if err != nil || got.Username != "admin" || got.SessionID != "session-1" || !IsSessionToken(token) {
		t.Fatalf("exchange err=%v %+v", err, got)
	}
	if sess, ok := s.LookupSession(t.Context(), token); !ok || sess.SessionID != "session-1" {
		t.Fatalf("session ok=%v %+v", ok, sess)
	}
	if _, _, _, err := s.ExchangeTicket(t.Context(), ticket); !errors.Is(err, embedapi.ErrEmbedTicketSpent) {
		t.Fatalf("ticket redeemed twice: %v", err)
	}
	if _, ok := s.PeekTicket(t.Context(), ticket); ok {
		t.Fatal("consumed ticket still peekable")
	}
}

func TestTicketExpires(t *testing.T) {
	s := newTestStore(t)
	ticket, _, err := s.IssueTicket(t.Context(), sessionClaims())
	if err != nil {
		t.Fatal(err)
	}
	s.now = func() time.Time { return time.Now().Add(TicketTTL + time.Second) }
	if _, ok := s.PeekTicket(t.Context(), ticket); ok {
		t.Fatal("expired ticket peekable")
	}
	if _, _, _, err := s.ExchangeTicket(t.Context(), ticket); !errors.Is(err, embedapi.ErrEmbedTicketSpent) {
		t.Fatalf("expired ticket redeemed: %v", err)
	}
}

func TestExchangeKeepsTicketWhenSessionInsertFails(t *testing.T) {
	s := newTestStore(t)
	ticket, _, err := s.IssueTicket(t.Context(), sessionClaims())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.db.For(context.Background()).Migrator().DropTable(&store.EmbedSession{}); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := s.ExchangeTicket(t.Context(), ticket); err == nil || errors.Is(err, embedapi.ErrEmbedTicketSpent) {
		t.Fatalf("want insert failure, got %v", err)
	}
	if err := s.db.For(context.Background()).AutoMigrate(&store.EmbedSession{}); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := s.ExchangeTicket(t.Context(), ticket); err != nil {
		t.Fatalf("ticket lost after failed insert: %v", err)
	}
}

func TestIssueRejectsIncompleteClaims(t *testing.T) {
	s := newTestStore(t)
	bad := []embedapi.EmbedClaims{
		{Kind: embedapi.EmbedConversation, SessionID: "r", GraspOrigin: "http://g"},
		{Kind: "share", SessionID: "r", GraspOrigin: "http://g"},
		{Kind: "other", SessionID: "r", Username: "u", GraspOrigin: "http://g"},
		{Kind: embedapi.EmbedConversation, SessionID: "r", Username: "u"},
	}
	for i, c := range bad {
		if _, _, err := s.IssueTicket(t.Context(), c); err == nil {
			t.Fatalf("case %d: expected error", i)
		}
	}
}

func TestSessionLookup(t *testing.T) {
	s := newTestStore(t)
	token, _, err := s.CreateSession(sessionClaims())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(token, SessionPrefix) || !IsSessionToken(token) {
		t.Fatalf("token shape %q", token)
	}
	c, ok := s.LookupSession(t.Context(), token)
	if !ok || c.Username != "admin" || c.Kind != embedapi.EmbedConversation {
		t.Fatalf("lookup ok=%v %+v", ok, c)
	}
	if _, ok := s.LookupSession(t.Context(), strings.TrimPrefix(token, SessionPrefix)); ok {
		t.Fatal("unprefixed token accepted")
	}
}

func TestPreUpgradePublicCredentialsCannotAuthorizeADrawer(t *testing.T) {
	for _, kind := range []embedapi.EmbedKind{"share", "app-preview", "session"} {
		t.Run(string(kind), func(t *testing.T) {
			s := newTestStore(t)
			db := s.db.For(t.Context())
			secret, err := newSecret()
			if err != nil {
				t.Fatal(err)
			}
			token := SessionPrefix + secret
			expiry := time.Now().Add(time.Hour)
			for _, row := range []any{
				&store.EmbedTicket{TicketHash: hashSecret(secret), Kind: kind, SessionID: "session", Username: "owner", GraspOrigin: "http://grasp.example", ExpiresAt: expiry},
				&store.EmbedSession{TokenHash: hashSecret(token), Kind: kind, SessionID: "session", Username: "owner", ExpiresAt: expiry},
			} {
				if err := db.Create(row).Error; err != nil {
					t.Fatal(err)
				}
			}
			if c, ok := s.PeekTicket(t.Context(), secret); ok || c != nil {
				t.Fatalf("old ticket visible: %v", c)
			}
			if _, issued, _, err := s.ExchangeTicket(t.Context(), secret); !errors.Is(err, embedapi.ErrEmbedTicketSpent) || issued != "" {
				t.Fatalf("old ticket redeemed: %v", err)
			}
			if c, ok := s.LookupSession(t.Context(), token); ok || c != nil {
				t.Fatalf("old session granted: %v", c)
			}
		})
	}
}

func TestSessionExpires(t *testing.T) {
	s := newTestStore(t)
	token, _, err := s.CreateSession(sessionClaims())
	if err != nil {
		t.Fatal(err)
	}
	s.now = func() time.Time { return time.Now().Add(SessionTTL + time.Second) }
	if _, ok := s.LookupSession(t.Context(), token); ok {
		t.Fatal("expired session accepted")
	}
}
