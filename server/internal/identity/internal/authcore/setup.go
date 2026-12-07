package auth

import (
	"crypto/subtle"
	"errors"
	"strings"
	"time"

	models "github.com/cocofhu/grasp/internal/identity/compatrows"
	"gorm.io/gorm"
)

const setupCodeLifetime = 30 * time.Minute

var (
	errSetupCode     = errors.New("invalid or expired setup code")
	errSetupComplete = errors.New("setup is already complete")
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
		Updates(map[string]any{"setup_code_hash": tokenDigest(code), "setup_expires_at": time.Now().Add(setupCodeLifetime)})
	if result.Error != nil {
		return "", result.Error
	}
	if result.RowsAffected == 0 {
		return "", errSetupComplete
	}
	return code, nil
}

func (s *Service) setup(code, username, password string) (*IssuedSession, error) {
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

	var session *IssuedSession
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

func matchesCode(hash, code string) bool {
	return len(code) == 64 && subtle.ConstantTimeCompare([]byte(hash), []byte(tokenDigest(code))) == 1
}
