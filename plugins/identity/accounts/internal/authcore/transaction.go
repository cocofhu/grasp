package auth

import (
	"context"
	"crypto/rand"
	"errors"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/rs/zerolog/log"
	"gorm.io/gorm"
)

const (
	setupLock = "grasp:accounts:setup-lock"
	adminLock = "grasp:accounts:admin-lock"
)

var releaseLock = redis.NewScript(`
if redis.call('GET', KEYS[1]) == ARGV[1] then
  return redis.call('DEL', KEYS[1])
end
return 0`)

// Only first-account setup and active administrator removal have a shared
// invariant across usernames. Keep the transaction deadline inside the lease.
func (s *Service) transaction(ctx context.Context, lock string, change func(*gorm.DB) error) error {
	db := s.db.For(ctx)
	if lock == "" {
		return db.WithContext(ctx).Transaction(change)
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	token := rand.Text()
	for {
		acquired, err := s.Redis.SetNX(ctx, lock, token, 30*time.Second).Result()
		if err != nil {
			return err
		}
		if acquired {
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(10 * time.Millisecond):
		}
	}
	defer func() {
		release, stop := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer stop()
		if err := releaseLock.Run(release, s.Redis, []string{lock}, token).Err(); err != nil {
			log.Ctx(ctx).Warn().Err(err).Bool("setup", lock == setupLock).Msg("account lock release failed, awaiting lease expiry")
		}
	}()
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := change(tx); err != nil {
			return err
		}
		owner, err := s.Redis.Get(ctx, lock).Result()
		if err != nil {
			return err
		}
		if owner != token {
			return errors.New("account lock ownership lost")
		}
		return nil
	})
}
