package auth

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	"gorm.io/gorm"
)

const setupCodeLifetime = 30 * time.Minute

var (
	errSetupCode     = errors.New("invalid_setup_code")
	errSetupComplete = errors.New("setup_complete")
)

func (s *Service) installation() (models.Installation, error) {
	var state models.Installation
	err := s.db.Take(&state, models.InstallationRowID).Error
	return state, err
}

// IssueSetupCode is invoked only by the server's deployment command.
func (s *Service) IssueSetupCode() (string, error) {
	code, err := newToken()
	if err != nil {
		return "", err
	}
	result := s.db.Model(&models.Installation{}).Where("id = ? AND initialized_at IS NULL", models.InstallationRowID).
		Updates(map[string]any{"setup_code_hash": setupCodeHash(code), "setup_expires_at": time.Now().Add(setupCodeLifetime)})
	if result.Error != nil {
		return "", result.Error
	}
	if result.RowsAffected == 0 {
		return "", errSetupComplete
	}
	return code, nil
}

func (s *Service) setup(code, username, password string) (*models.Session, error) {
	state, err := s.installation()
	if err != nil {
		return nil, err
	}
	if state.InitializedAt != nil {
		return nil, errSetupComplete
	}
	code = strings.TrimSpace(code)
	if state.SetupExpiresAt == nil || !time.Now().Before(*state.SetupExpiresAt) || !matchesCode(state.SetupCodeHash, code) {
		return nil, errSetupCode
	}
	account, err := newAccount(username, password, true)
	if err != nil {
		return nil, err
	}

	var session *models.Session
	err = s.db.Transaction(func(tx *gorm.DB) error {
		now := time.Now()
		result := tx.Model(&models.Installation{}).
			Where("id = ? AND initialized_at IS NULL AND setup_code_hash = ? AND setup_expires_at > ?", state.ID, state.SetupCodeHash, now).
			Updates(map[string]any{"initialized_at": now, "setup_code_hash": "", "setup_expires_at": nil})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return errSetupCode
		}
		if err := tx.Create(&account).Error; err != nil {
			return err
		}
		session, err = s.createSession(tx, account)
		return err
	})
	if errors.Is(err, errSetupCode) {
		if latest, lookupErr := s.installation(); lookupErr == nil && latest.InitializedAt != nil {
			return nil, errSetupComplete
		}
	}
	return session, err
}

func setupCodeHash(code string) string {
	sum := sha256.Sum256([]byte(code))
	return hex.EncodeToString(sum[:])
}

func matchesCode(hash, code string) bool {
	return len(code) == 64 && subtle.ConstantTimeCompare([]byte(hash), []byte(setupCodeHash(code))) == 1
}
