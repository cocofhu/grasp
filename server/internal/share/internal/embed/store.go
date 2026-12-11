// Package embed issues the credentials behind the preview-page chat drawer.
//
// A Grasp page mints a one-shot ticket; the preview tab carries it in its URL
// fragment; the drawer (served from the Grasp origin) redeems it for a bearer
// session bound to one run/node. Tickets are visible to the preview app, so
// they are short-lived, single-use, and only redeemable from the Grasp origin.
package embed

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/models"
	sharestore "github.com/cocofhu/grasp/internal/share/internal/store"

	"gorm.io/gorm"
)

const (
	TicketTTL        = 60 * time.Second
	SessionTTL       = 12 * time.Hour
	DrawerSessionTTL = 30 * time.Minute

	// SessionPrefix marks drawer bearer tokens so share-link handlers can tell
	// them apart from share tokens by shape alone.
	SessionPrefix       = "gse_"
	DrawerSessionPrefix = "gdo_"
	DrawerTicketPrefix  = "gdt_"

	secretBytes = 16
)

var (
	ErrInvalid = errors.New("invalid embed claims")
	// ErrTicketSpent covers unknown, expired and already redeemed tickets.
	ErrTicketSpent = errors.New("embed ticket spent")
)

// Claims is what a ticket or session is bound to.
type Claims struct {
	Kind           models.EmbedKind
	RunID          string
	NodeID         string
	Username       string
	ShareTokenHash string
	// Lane is the share-link visitor lane a share embed converses on.
	Lane        string
	GraspOrigin string
	ExpiresAt   time.Time
}

type Store struct {
	db  database.Handle
	now func() time.Time
}

func NewStore(db *gorm.DB) *Store {
	return &Store{db: database.NewHandle(db), now: time.Now}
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

// ValidTicketShape recognizes plain and signed-in drawer tickets.
func ValidTicketShape(s string) bool {
	return validSecretShape(strings.TrimPrefix(strings.TrimSpace(s), DrawerTicketPrefix))
}

func validSecretShape(s string) bool {
	if len(s) != secretBytes*2 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

// IsSessionToken reports whether s has the drawer bearer token shape.
func IsSessionToken(s string) bool {
	s = strings.TrimSpace(s)
	for _, prefix := range []string{SessionPrefix, DrawerSessionPrefix} {
		if strings.HasPrefix(s, prefix) {
			return validSecretShape(strings.TrimPrefix(s, prefix))
		}
	}
	return false
}

func validClaims(c Claims) bool {
	if strings.TrimSpace(c.RunID) == "" || strings.TrimSpace(c.NodeID) == "" {
		return false
	}
	switch c.Kind {
	case models.EmbedKindSession, models.EmbedKindSolo:
		return strings.TrimSpace(c.Username) != ""
	case models.EmbedKindShare, models.EmbedKindAppPreview:
		return strings.TrimSpace(c.ShareTokenHash) != ""
	default:
		return false
	}
}

// IssueTicket mints a one-shot ticket. GraspOrigin is the browser-facing
// origin the drawer must be loaded from.
func (s *Store) IssueTicket(c Claims) (string, time.Time, error) {
	if s == nil || s.db.For(context.Background()) == nil {
		return "", time.Time{}, errors.New("embed store unavailable")
	}
	if !validClaims(c) || strings.TrimSpace(c.GraspOrigin) == "" {
		return "", time.Time{}, ErrInvalid
	}
	ticket, err := newSecret()
	if err != nil {
		return "", time.Time{}, err
	}
	if c.Kind == models.EmbedKindSession {
		ticket = DrawerTicketPrefix + ticket
	}
	now := s.now()
	exp := now.Add(TicketTTL)
	row := sharestore.EmbedTicket{
		TicketHash:     hashSecret(ticket),
		Kind:           c.Kind,
		RunID:          strings.TrimSpace(c.RunID),
		NodeID:         strings.TrimSpace(c.NodeID),
		Username:       strings.TrimSpace(c.Username),
		ShareTokenHash: strings.TrimSpace(c.ShareTokenHash),
		Lane:           strings.TrimSpace(c.Lane),
		GraspOrigin:    strings.TrimRight(strings.TrimSpace(c.GraspOrigin), "/"),
		ExpiresAt:      exp,
	}
	err = s.db.For(context.Background()).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("expires_at <= ?", now).Delete(&sharestore.EmbedTicket{}).Error; err != nil {
			return err
		}
		return tx.Create(&row).Error
	})
	if err != nil {
		return "", time.Time{}, err
	}
	return ticket, exp, nil
}

func ticketClaims(row sharestore.EmbedTicket) *Claims {
	return &Claims{
		Kind:           row.Kind,
		RunID:          row.RunID,
		NodeID:         row.NodeID,
		Username:       row.Username,
		ShareTokenHash: row.ShareTokenHash,
		Lane:           row.Lane,
		GraspOrigin:    row.GraspOrigin,
		ExpiresAt:      row.ExpiresAt,
	}
}

// PeekTicket returns the claims of an unexpired, unconsumed ticket without
// consuming it. The sandbox uses it to learn which origin serves the drawer.
func (s *Store) PeekTicket(ticket string) (*Claims, bool) {
	if s == nil || s.db.For(context.Background()) == nil || !ValidTicketShape(ticket) {
		return nil, false
	}
	var row sharestore.EmbedTicket
	err := s.db.For(context.Background()).Where("ticket_hash = ? AND consumed_at IS NULL AND expires_at > ?", hashSecret(ticket), s.now()).
		First(&row).Error
	if err != nil {
		return nil, false
	}
	return ticketClaims(row), true
}

func redeemTicketTx(tx *gorm.DB, ticket string, now time.Time) (*Claims, error) {
	h := hashSecret(ticket)
	res := tx.Model(&sharestore.EmbedTicket{}).
		Where("ticket_hash = ? AND consumed_at IS NULL AND expires_at > ?", h, now).
		Update("consumed_at", now)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected != 1 {
		return nil, ErrTicketSpent
	}
	var row sharestore.EmbedTicket
	if err := tx.Where("ticket_hash = ?", h).First(&row).Error; err != nil {
		return nil, err
	}
	return ticketClaims(row), nil
}

// ExchangeTicket redeems a ticket and mints its drawer token in one
// transaction, so a failed insert leaves the ticket redeemable.
func (s *Store) ExchangeTicket(ticket string) (*Claims, string, time.Time, error) {
	if s == nil || s.db.For(context.Background()) == nil {
		return nil, "", time.Time{}, errors.New("embed store unavailable")
	}
	if !ValidTicketShape(ticket) {
		return nil, "", time.Time{}, ErrTicketSpent
	}
	var (
		claims *Claims
		token  string
		exp    time.Time
	)
	now := s.now()
	err := s.db.For(context.Background()).Transaction(func(tx *gorm.DB) error {
		c, err := redeemTicketTx(tx, ticket, now)
		if err != nil {
			return err
		}
		claims = c
		token, exp, err = createSessionTx(tx, *c, now)
		return err
	})
	if err != nil {
		return nil, "", time.Time{}, err
	}
	return claims, token, exp, nil
}

func createSessionTx(tx *gorm.DB, c Claims, now time.Time) (string, time.Time, error) {
	if !validClaims(c) {
		return "", time.Time{}, ErrInvalid
	}
	secret, err := newSecret()
	if err != nil {
		return "", time.Time{}, err
	}
	prefix, ttl := SessionPrefix, SessionTTL
	if c.Kind == models.EmbedKindSession {
		prefix, ttl = DrawerSessionPrefix, DrawerSessionTTL
	}
	token := prefix + secret
	exp := now.Add(ttl)
	row := sharestore.EmbedSession{
		TokenHash:      hashSecret(token),
		Kind:           c.Kind,
		RunID:          strings.TrimSpace(c.RunID),
		NodeID:         strings.TrimSpace(c.NodeID),
		Username:       strings.TrimSpace(c.Username),
		ShareTokenHash: strings.TrimSpace(c.ShareTokenHash),
		Lane:           strings.TrimSpace(c.Lane),
		ExpiresAt:      exp,
	}
	if err := tx.Where("expires_at <= ?", now).Delete(&sharestore.EmbedSession{}).Error; err != nil {
		return "", time.Time{}, err
	}
	if err := tx.Create(&row).Error; err != nil {
		return "", time.Time{}, err
	}
	return token, exp, nil
}

// LookupSession resolves an unexpired drawer bearer token.
func (s *Store) LookupSession(token string) (*Claims, bool) {
	if s == nil || s.db.For(context.Background()) == nil || !IsSessionToken(token) {
		return nil, false
	}
	var row sharestore.EmbedSession
	err := s.db.For(context.Background()).Where("token_hash = ? AND expires_at > ?", hashSecret(token), s.now()).First(&row).Error
	if err != nil {
		return nil, false
	}
	return &Claims{
		Kind:           row.Kind,
		RunID:          row.RunID,
		NodeID:         row.NodeID,
		Username:       row.Username,
		ShareTokenHash: row.ShareTokenHash,
		Lane:           row.Lane,
		ExpiresAt:      row.ExpiresAt,
	}, true
}

// InvalidateShare drops sessions derived from a share link token hash.
func (s *Store) InvalidateShare(tokenHashes ...string) {
	if s == nil || s.db.For(context.Background()) == nil || len(tokenHashes) == 0 {
		return
	}
	db := s.db.For(context.Background())
	_ = db.Where("share_token_hash IN ?", tokenHashes).Delete(&sharestore.EmbedTicket{}).Error
	_ = db.Where("share_token_hash IN ?", tokenHashes).Delete(&sharestore.EmbedSession{}).Error
}
