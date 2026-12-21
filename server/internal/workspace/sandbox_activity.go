package workspace

import (
	"context"
	"crypto/rand"
	"errors"
	"sync"
	"time"

	"github.com/rs/zerolog/log"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/models"
)

// Short-lived registrations let another control plane distinguish a live
// admission from an interrupted one without holding a transaction across I/O.
const (
	activityPrefix = "internal.sandbox.activity."
	activityTTL    = 2 * time.Minute
)

func (l *SandboxCapacityLock) Track(ctx context.Context, activity string) (func(), error) {
	// Concurrent contenders cannot release each other's registration.
	row := models.Setting{Key: activityPrefix + rand.Text(), Value: activity}
	if err := l.db.For(ctx).Create(&row).Error; err != nil {
		return nil, err
	}
	return l.maintain(row, nil), nil
}

type activityKey struct{}

type activityOwner struct {
	lock *SandboxCapacityLock
	key  string
}

// CheckSandboxActivity validates the exact registration after blocking I/O.
// A peer may already own the same activity name under a different key.
func CheckSandboxActivity(ctx context.Context) error {
	owner, ok := ctx.Value(activityKey{}).(activityOwner)
	if !ok {
		return nil
	}
	var row models.Setting
	result := owner.lock.db.For(ctx).Select("updated_at").
		Where("? = ?", clause.Column{Name: "key"}, owner.key).Find(&row)
	if result.Error != nil {
		return result.Error
	}
	// Include any time spent waiting for the database in the age check.
	if result.RowsAffected == 0 || time.Since(row.UpdatedAt) > activityTTL {
		return errors.New("sandbox activity expired")
	}
	return ctx.Err()
}

// TryTrack registers one owner across control planes. A nil release means
// another owner is still active. The returned context is cancelled on loss.
func (l *SandboxCapacityLock) TryTrack(ctx context.Context, activity string) (context.Context, func(), error) {
	row := models.Setting{Key: activityPrefix + rand.Text(), Value: activity}
	var active bool
	err := l.db.For(ctx).Transaction(func(tx *gorm.DB) error {
		ctx := database.WithTx(ctx, tx)
		if err := l.Acquire(ctx); err != nil {
			return err
		}
		var err error
		active, err = l.Active(ctx, activity)
		if err != nil || active {
			return err
		}
		return tx.Create(&row).Error
	})
	if err != nil || active {
		return nil, nil, err
	}
	owned, cancel := context.WithCancel(context.WithValue(ctx, activityKey{}, activityOwner{l, row.Key}))
	return owned, l.maintain(row, cancel), nil
}

func (l *SandboxCapacityLock) maintain(row models.Setting, cancel context.CancelFunc) func() {
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		ticker := time.NewTicker(activityTTL / 4)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				now := time.Now()
				// Expiration is final. A late heartbeat cannot revive an owner
				// after another control plane has taken over.
				ctx, stop := context.WithTimeout(context.Background(), activityTTL/4)
				result := l.db.For(ctx).Model(&row).
					Where("updated_at >= ?", now.Add(-activityTTL)).Update("updated_at", now)
				stop()
				if result.Error != nil {
					log.Warn().Err(result.Error).Msg("renew sandbox activity")
					if cancel != nil {
						cancel()
					}
					// Protect the registration until the worker actually
					// exits. Some operations cannot cancel an in-flight call.
					continue
				}
				if result.RowsAffected == 0 {
					if cancel != nil {
						cancel()
					}
					return
				}
			}
		}
	})
	return sync.OnceFunc(func() {
		if cancel != nil {
			cancel()
		}
		close(done)
		wg.Wait()
		if err := l.db.For(context.Background()).Where("(? LIKE ? AND updated_at < ?) OR ? = ?",
			clause.Column{Name: "key"}, activityPrefix+"%", time.Now().Add(-activityTTL),
			clause.Column{Name: "key"}, row.Key).Delete(&models.Setting{}).Error; err != nil {
			log.Warn().Err(err).Msg("release sandbox activity")
		}
	})
}

func (l *SandboxCapacityLock) Active(ctx context.Context, activity string) (bool, error) {
	var n int64
	err := l.db.For(ctx).Model(&models.Setting{}).
		Where("? LIKE ? AND ? = ? AND updated_at >= ?", clause.Column{Name: "key"}, activityPrefix+"%",
			clause.Column{Name: "value"}, activity, time.Now().Add(-activityTTL)).Count(&n).Error
	return n != 0, err
}
