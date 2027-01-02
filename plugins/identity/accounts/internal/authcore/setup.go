package auth

import (
	"context"
	"crypto/subtle"
	"errors"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/rs/zerolog/log"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/identity/accounts/internal/store"
)

const (
	setupCodeKey      = "grasp:accounts:setup-code"
	setupCodeLifetime = 30 * time.Minute
)

var (
	errSetupCode     = errors.New("invalid or expired setup code")
	errSetupComplete = errors.New("setup is already complete")
)

func setupRequired(db *gorm.DB) (bool, error) {
	var account store.Account
	result := db.Select("username").Limit(1).Find(&account)
	return result.RowsAffected == 0, result.Error
}

func (s *Service) duringSetup(ctx context.Context, change func(*gorm.DB) error) error {
	return s.transaction(ctx, setupLock, func(tx *gorm.DB) error {
		required, err := setupRequired(tx)
		if err != nil {
			return err
		}
		if !required {
			return errSetupComplete
		}
		return change(tx)
	})
}

// IssueSetupCode replaces any outstanding digest and starts a new expiry.
func (s *Service) IssueSetupCode(ctx context.Context) (string, error) {
	code, err := newToken()
	if err != nil {
		return "", err
	}
	err = s.duringSetup(ctx, func(tx *gorm.DB) error {
		return s.Redis.Set(tx.Statement.Context, setupCodeKey, tokenDigest(code), setupCodeLifetime).Err()
	})
	if err != nil {
		return "", err
	}
	return code, nil
}

func (s *Service) setup(ctx context.Context, code, username, password string) (*IssuedSession, error) {
	var session *IssuedSession
	err := s.duringSetup(ctx, func(tx *gorm.DB) error {
		digest, err := s.Redis.Get(tx.Statement.Context, setupCodeKey).Result()
		if errors.Is(err, redis.Nil) {
			return errSetupCode
		}
		if err != nil {
			return err
		}
		if subtle.ConstantTimeCompare([]byte(digest), []byte(tokenDigest(strings.TrimSpace(code)))) != 1 {
			return errSetupCode
		}
		account, err := newAccount(username, password, true)
		if err != nil {
			return err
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
	if err != nil {
		return nil, err
	}
	// Once the account exists, even an unexpired code cannot reopen setup.
	if err := s.Redis.Del(ctx, setupCodeKey).Err(); err != nil {
		log.Ctx(ctx).Warn().Err(err).Msg("setup code cleanup failed, awaiting expiry")
	}
	return session, nil
}
