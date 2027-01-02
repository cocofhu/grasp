// Package embed issues the credentials behind the preview-page chat drawer.
//
// A Grasp page mints a one-shot ticket; the preview tab carries it in its URL
// fragment; the drawer (served from the Grasp origin) redeems it for a bearer
// session bound to one session. Tickets are visible to the preview app, so
// they are short-lived, single-use, and only redeemable from the Grasp origin.
package embed

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"time"

	"gorm.io/gorm"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	identitycodes "github.com/cocofhu/grasp/plugins/identity/api/errcodes"
	embedapi "github.com/cocofhu/grasp/plugins/page-harness/embed/api"
	"github.com/cocofhu/grasp/plugins/page-harness/embed/internal/store"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

const (
	TicketTTL  = 60 * time.Second
	SessionTTL = 12 * time.Hour

	// SessionPrefix identifies the authenticated drawer bearer token.
	SessionPrefix = "gse_"
	secretBytes   = 16
)

var (
	errUnavailable = apperr.New(http.StatusServiceUnavailable, identitycodes.EmbedUnavailable, "embed unavailable", nil)
	errInvalid     = errors.New("invalid embed claims")
	errSpent       = apperr.Wrap(embedapi.ErrEmbedTicketSpent, http.StatusUnauthorized, identitycodes.EmbedTicketInvalid, "The preview ticket is invalid or has expired. Reopen the preview", nil)
)

func issueFailure(err error) error {
	return apperr.Wrap(err, http.StatusInternalServerError, identitycodes.EmbedTicketFailed, "The embedded preview ticket could not be issued", nil)
}

type Store struct {
	db  database.Handle
	now func() time.Time
}

func NewStore(db *gorm.DB) *Store {
	// Match the precision of the timestamps read back during redemption.
	return &Store{db: database.NewHandle(db), now: func() time.Time { return db.NowFunc() }}
}

func hashSecret(s string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(s)))
	return hex.EncodeToString(sum[:])
}

func newSecret() (string, error) {
	buf := make([]byte, secretBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// ValidTicketShape recognizes single-use Conversation drawer tickets.
func ValidTicketShape(s string) bool { return validSecretShape(strings.TrimSpace(s)) }

func validSecretShape(s string) bool {
	if len(s) != secretBytes*2 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

// IsSessionToken reports whether s has the drawer bearer token shape.
func IsSessionToken(s string) bool {
	secret, ok := strings.CutPrefix(strings.TrimSpace(s), SessionPrefix)
	return ok && validSecretShape(secret)
}

func validClaims(c embedapi.EmbedClaims) bool {
	return c.Kind == embedapi.EmbedConversation && strings.TrimSpace(c.SessionID) != "" && strings.TrimSpace(c.Username) != ""
}

// IssueTicket mints a one-shot ticket. GraspOrigin is the browser-facing
// origin the drawer must be loaded from.
func (s *Store) IssueTicket(ctx context.Context, c embedapi.EmbedClaims) (string, time.Time, error) {
	if s == nil || s.db.For(ctx) == nil {
		return "", time.Time{}, errUnavailable
	}
	if !validClaims(c) || strings.TrimSpace(c.GraspOrigin) == "" {
		return "", time.Time{}, issueFailure(errInvalid)
	}
	ticket, err := newSecret()
	if err != nil {
		return "", time.Time{}, issueFailure(err)
	}
	now := s.now()
	exp := now.Add(TicketTTL)
	row := store.EmbedTicket{
		TicketHash:  hashSecret(ticket),
		Kind:        c.Kind,
		SessionID:   strings.TrimSpace(c.SessionID),
		Username:    strings.TrimSpace(c.Username),
		GraspOrigin: strings.TrimRight(strings.TrimSpace(c.GraspOrigin), "/"),
		ExpiresAt:   exp,
	}
	err = s.db.For(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("expires_at <= ?", now).Delete(&store.EmbedTicket{}).Error; err != nil {
			return err
		}
		return tx.Create(&row).Error
	})
	if err != nil {
		return "", time.Time{}, issueFailure(err)
	}
	return ticket, exp, nil
}

func ticketClaims(row store.EmbedTicket) *embedapi.EmbedClaims {
	return &embedapi.EmbedClaims{
		Kind:        row.Kind,
		SessionID:   row.SessionID,
		Username:    row.Username,
		GraspOrigin: row.GraspOrigin,
		ExpiresAt:   row.ExpiresAt,
	}
}

// PeekTicket returns the claims of an unexpired, unconsumed ticket without
// consuming it. The sandbox uses it to learn which origin serves the drawer.
func (s *Store) PeekTicket(ctx context.Context, ticket string) (*embedapi.EmbedClaims, bool) {
	if s == nil || s.db.For(ctx) == nil || !ValidTicketShape(ticket) {
		return nil, false
	}
	var row store.EmbedTicket
	err := s.db.For(ctx).Where("ticket_hash = ? AND consumed_at IS NULL AND expires_at > ?", hashSecret(ticket), s.now()).
		First(&row).Error
	if err != nil {
		return nil, false
	}
	claims := ticketClaims(row)
	if !validClaims(*claims) || claims.GraspOrigin == "" {
		return nil, false
	}
	return claims, true
}

func redeemTicketTx(tx *gorm.DB, ticket string, now time.Time) (*embedapi.EmbedClaims, error) {
	h := hashSecret(ticket)
	res := tx.Model(&store.EmbedTicket{}).
		Where("ticket_hash = ? AND consumed_at IS NULL AND expires_at > ?", h, now).
		Update("consumed_at", now)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected != 1 {
		return nil, embedapi.ErrEmbedTicketSpent
	}
	var row store.EmbedTicket
	if err := tx.Where("ticket_hash = ?", h).First(&row).Error; err != nil {
		return nil, err
	}
	claims := ticketClaims(row)
	if !validClaims(*claims) || claims.GraspOrigin == "" {
		return nil, embedapi.ErrEmbedTicketSpent
	}
	return claims, nil
}

// ExchangeTicket redeems a ticket and mints its drawer token in one
// transaction, so a failed insert leaves the ticket redeemable.
func (s *Store) ExchangeTicket(ctx context.Context, ticket string) (*embedapi.EmbedClaims, string, time.Time, error) {
	if s == nil || s.db.For(ctx) == nil {
		return nil, "", time.Time{}, errUnavailable
	}
	if !ValidTicketShape(ticket) {
		return nil, "", time.Time{}, errSpent
	}
	var (
		claims *embedapi.EmbedClaims
		token  string
		exp    time.Time
	)
	now := s.now()
	err := s.db.For(ctx).Transaction(func(tx *gorm.DB) error {
		c, err := redeemTicketTx(tx, ticket, now)
		if err != nil {
			return err
		}
		claims = c
		token, exp, err = createSessionTx(tx, *c, now)
		return err
	})
	if errors.Is(err, embedapi.ErrEmbedTicketSpent) {
		return nil, "", time.Time{}, errSpent
	}
	if err != nil {
		return nil, "", time.Time{}, apperr.Wrap(err, http.StatusInternalServerError, identitycodes.EmbedSessionFailed, "The embedded session could not be opened", nil)
	}
	return claims, token, exp, nil
}

func createSessionTx(tx *gorm.DB, c embedapi.EmbedClaims, now time.Time) (string, time.Time, error) {
	secret, err := newSecret()
	if err != nil {
		return "", time.Time{}, err
	}
	token := SessionPrefix + secret
	exp := now.Add(SessionTTL)
	row := store.EmbedSession{
		TokenHash: hashSecret(token),
		Kind:      c.Kind,
		SessionID: strings.TrimSpace(c.SessionID),
		Username:  strings.TrimSpace(c.Username),
		ExpiresAt: exp,
	}
	if err := tx.Where("expires_at <= ?", now).Delete(&store.EmbedSession{}).Error; err != nil {
		return "", time.Time{}, err
	}
	if err := tx.Create(&row).Error; err != nil {
		return "", time.Time{}, err
	}
	return token, exp, nil
}

// LookupSession resolves an unexpired drawer bearer token.
func (s *Store) LookupSession(ctx context.Context, token string) (*embedapi.EmbedClaims, bool) {
	if s == nil || s.db.For(ctx) == nil || !IsSessionToken(token) {
		return nil, false
	}
	var row store.EmbedSession
	err := s.db.For(ctx).Where("token_hash = ? AND expires_at > ?", hashSecret(token), s.now()).First(&row).Error
	if err != nil {
		return nil, false
	}
	claims := &embedapi.EmbedClaims{
		Kind:      row.Kind,
		SessionID: row.SessionID,
		Username:  row.Username,
		ExpiresAt: row.ExpiresAt,
	}
	if !validClaims(*claims) {
		return nil, false
	}
	return claims, true
}
