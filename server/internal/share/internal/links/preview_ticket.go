package gateshare

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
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
	// Preview tickets are short-lived so they may appear in WS query strings
	// without matching the long-lived share-token prohibition in SECURITY.md.
	previewTicketTTL      = 2 * time.Minute
	maxTicketsPerLink     = 8
	previewTicketHexBytes = 16
)

// PreviewTicketClaims is the server-side resolution of a public preview ticket.
type PreviewTicketClaims struct {
	TokenHash string
	RunID     string
	NodeID    string
	Port      int
	Purpose   models.PreviewTicketPurpose
	ExpiresAt time.Time
}

// TicketStore issues short-lived preview tickets keyed by share-link token hash.
type TicketStore struct {
	db database.Handle
}

// NewTicketStore builds a DB-backed preview ticket store.
func NewTicketStore(db *gorm.DB) *TicketStore {
	return &TicketStore{db: database.NewHandle(db)}
}

// Issue creates a short-lived ticket bound to tokenHash + run/node/port/purpose.
// port is 0 for a VNC ticket.
func (s *TicketStore) Issue(tokenHash, runID, nodeID string, port int, input models.PreviewTicketPurpose) (string, time.Time, error) {
	if s == nil || s.db.For(context.Background()) == nil {
		return "", time.Time{}, errors.New("ticket store unavailable")
	}
	tokenHash = strings.TrimSpace(tokenHash)
	runID = strings.TrimSpace(runID)
	nodeID = strings.TrimSpace(nodeID)
	purpose := normalizePreviewPurpose(input)
	if tokenHash == "" || runID == "" || nodeID == "" || purpose == models.PreviewPurposeUnset || port < 0 {
		return "", time.Time{}, errors.New("invalid ticket claims")
	}
	// A VNC ticket watches the node's sandbox desktop; only API tickets name a port.
	if port == 0 && purpose != models.PreviewPurposeVNC {
		return "", time.Time{}, errors.New("invalid ticket claims")
	}
	buf := make([]byte, previewTicketHexBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", time.Time{}, err
	}
	ticket := hex.EncodeToString(buf)
	now := time.Now()
	exp := now.Add(previewTicketTTL)
	row := sharestore.GateSharePreviewTicket{
		TokenHash: tokenHash,
		Ticket:    ticket,
		RunID:     runID,
		NodeID:    nodeID,
		Port:      port,
		Purpose:   purpose,
		ExpiresAt: exp,
	}
	err := s.db.For(context.Background()).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("token_hash = ? AND expires_at <= ?", tokenHash, now).
			Delete(&sharestore.GateSharePreviewTicket{}).Error; err != nil {
			return err
		}
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
		var alive []sharestore.GateSharePreviewTicket
		if err := tx.Where("token_hash = ?", tokenHash).Order("id ASC").Find(&alive).Error; err != nil {
			return err
		}
		if len(alive) <= maxTicketsPerLink {
			return nil
		}
		drop := alive[:len(alive)-maxTicketsPerLink]
		ids := make([]uint, len(drop))
		for i, r := range drop {
			ids[i] = r.ID
		}
		return tx.Where("id IN ?", ids).Delete(&sharestore.GateSharePreviewTicket{}).Error
	})
	if err != nil {
		return "", time.Time{}, err
	}
	return ticket, exp, nil
}

// Lookup validates an unexpired ticket and returns its claims (ticket is kept
// for refresh / reconnect within TTL; handshake does not consume it).
func (s *TicketStore) Lookup(ticket string) (*PreviewTicketClaims, bool) {
	if s == nil || s.db.For(context.Background()) == nil {
		return nil, false
	}
	ticket = strings.TrimSpace(ticket)
	if ticket == "" || len(ticket) != previewTicketHexBytes*2 {
		return nil, false
	}
	now := time.Now()
	var row sharestore.GateSharePreviewTicket
	db := s.db.For(context.Background())
	if err := db.Where("ticket = ? AND expires_at > ?", ticket, now).First(&row).Error; err != nil {
		_ = db.Where("expires_at <= ?", now).Delete(&sharestore.GateSharePreviewTicket{}).Error
		return nil, false
	}
	// Defense in depth: constant-time compare even though DB equality matched.
	got := []byte(row.Ticket)
	want := []byte(ticket)
	if len(got) != len(want) || subtle.ConstantTimeCompare(got, want) != 1 {
		return nil, false
	}
	return &PreviewTicketClaims{
		TokenHash: row.TokenHash,
		RunID:     row.RunID,
		NodeID:    row.NodeID,
		Port:      row.Port,
		Purpose:   row.Purpose,
		ExpiresAt: row.ExpiresAt,
	}, true
}

// Refresh extends the same app URL while its holder still has the share
// credential. Rotating the iframe URL would reload the app on every renewal.
func (s *TicketStore) Refresh(ticket, tokenHash string) bool {
	if len(ticket) != previewTicketHexBytes*2 || tokenHash == "" {
		return false
	}
	now := time.Now()
	res := s.db.For(context.Background()).Model(&sharestore.GateSharePreviewTicket{}).
		Where("ticket = ? AND token_hash = ? AND purpose = ? AND expires_at > ?", ticket, tokenHash, models.PreviewPurposeAPI, now).
		Update("expires_at", now.Add(previewTicketTTL))
	return res.Error == nil && res.RowsAffected == 1
}

// InvalidateByTokenHash deletes all tickets for a share-link token hash.
func (s *TicketStore) InvalidateByTokenHash(tokenHash string) {
	if s == nil || s.db.For(context.Background()) == nil || strings.TrimSpace(tokenHash) == "" {
		return
	}
	_ = s.db.For(context.Background()).Where("token_hash = ?", tokenHash).Delete(&sharestore.GateSharePreviewTicket{}).Error
}

func normalizePreviewPurpose(p models.PreviewTicketPurpose) models.PreviewTicketPurpose {
	switch purpose := models.PreviewTicketPurpose(strings.ToLower(strings.TrimSpace(string(p)))); purpose {
	case models.PreviewPurposeVNC, models.PreviewPurposeAPI:
		return purpose
	default:
		return models.PreviewPurposeUnset
	}
}

// InferPreviewMode is always remote desktop. Port-direct iframes are chosen by
// the node switch (directUrl), not by the port label.
func InferPreviewMode(label string) string {
	return string(models.PreviewPurposeVNC)
}
