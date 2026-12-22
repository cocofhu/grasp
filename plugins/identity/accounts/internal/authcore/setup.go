package auth

import (
	"context"
	"crypto/subtle"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/identity/accounts/internal/store"
)

const setupCodeLifetime = 30 * time.Minute

var (
	errSetupCode     = errors.New("invalid or expired setup code")
	errSetupComplete = errors.New("setup is already complete")
)

func (s *Service) installation(ctx context.Context) (store.Installation, error) {
	var state store.Installation
	err := s.db.For(ctx).WithContext(ctx).Take(&state, store.InstallationRowID).Error
	return state, err
}

// IssueSetupCode is invoked only by the server's deployment command.
func (s *Service) IssueSetupCode(ctx context.Context) (string, error) {
	code, err := newToken()
	if err != nil {
		return "", err
	}
	result := s.db.For(ctx).WithContext(ctx).Model(&store.Installation{}).Where("id = ? AND initialized_at IS NULL", store.InstallationRowID).
		Updates(map[string]any{"setup_code_hash": tokenDigest(code), "setup_expires_at": time.Now().Add(setupCodeLifetime)})
	if result.Error != nil {
		return "", result.Error
	}
	if result.RowsAffected == 0 {
		return "", errSetupComplete
	}
	return code, nil
}

func (s *Service) setup(ctx context.Context, code, username, password string) (*IssuedSession, error) {
	state, err := s.installation(ctx)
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
	err = s.db.For(ctx).WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		now := time.Now()
		result := tx.Model(&store.Installation{}).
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
		if err := s.recordChange(tx, account.Username, "account.bootstrap", account.Username); err != nil {
			return err
		}
		session, err = s.createSession(tx, account)
		return err
	})
	if errors.Is(err, errSetupCode) {
		if latest, lookupErr := s.installation(ctx); lookupErr == nil && latest.InitializedAt != nil {
			return nil, errSetupComplete
		}
	}
	return session, err
}

func matchesCode(hash, code string) bool {
	return len(code) == 64 && subtle.ConstantTimeCompare([]byte(hash), []byte(tokenDigest(code))) == 1
}
