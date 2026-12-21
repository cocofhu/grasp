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
	_, release, err := l.TrackWorker(ctx, activity)
	return release, err
}

// TrackWorker registers with the request context, but the worker outlives
// that request. Its own context ends on release or loss of the registration.
func (l *SandboxCapacityLock) TrackWorker(ctx context.Context, activity string) (context.Context, func(), error) {
	// Concurrent contenders cannot release each other's registration.
	row := models.Setting{Key: activityPrefix + rand.Text(), Value: activity}
	if err := l.db.For(ctx).WithContext(ctx).Create(&row).Error; err != nil {
		return nil, nil, err
	}
	return l.own(context.Background(), row)
}

type activityKey struct{}

type activityOwner struct {
	lock   *SandboxCapacityLock
	key    string
	parent *activityOwner
}

// CheckSandboxActivity validates the exact registration after blocking I/O.
// A peer may already own the same activity name under a different key.
func CheckSandboxActivity(ctx context.Context) error {
	owner, _ := ctx.Value(activityKey{}).(*activityOwner)
	for ; owner != nil; owner = owner.parent {
		if err := owner.check(ctx); err != nil {
			return err
		}
	}
	return nil
}

func (owner *activityOwner) check(ctx context.Context) error {
	var row models.Setting
	result := owner.lock.db.For(ctx).WithContext(ctx).Select("updated_at").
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
	err := l.db.For(ctx).WithContext(ctx).Transaction(func(tx *gorm.DB) error {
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
	return l.own(ctx, row)
}

// A transition nested under a resume must still belong to that resume.
func (l *SandboxCapacityLock) own(ctx context.Context, row models.Setting) (context.Context, func(), error) {
	parent, _ := ctx.Value(activityKey{}).(*activityOwner)
	owner := &activityOwner{lock: l, key: row.Key, parent: parent}
	owned, cancel := context.WithCancel(context.WithValue(ctx, activityKey{}, owner))
	return owned, l.maintain(row, cancel), nil
}

// Expiration is final. A late heartbeat cannot revive a previous owner.
// A database error cancels the worker, but keep trying to protect any
// in-flight operation until its caller releases the registration.
func (l *SandboxCapacityLock) renew(row models.Setting, cancel context.CancelFunc) bool {
	now := time.Now()
	ctx, stop := context.WithTimeout(context.Background(), activityTTL/4)
	defer stop()
	result := l.db.For(ctx).WithContext(ctx).Model(&row).
		Where("updated_at >= ?", now.Add(-activityTTL)).Update("updated_at", now)
	if result.Error != nil {
		log.Warn().Err(result.Error).Msg("renew sandbox activity")
		cancel()
		return true
	}
	if result.RowsAffected == 0 {
		cancel()
		return false
	}
	return true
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
				if !l.renew(row, cancel) {
					return
				}
			}
		}
	})
	return sync.OnceFunc(func() {
		cancel()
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
	err := l.db.For(ctx).WithContext(ctx).Model(&models.Setting{}).
		Where("? LIKE ? AND ? = ? AND updated_at >= ?", clause.Column{Name: "key"}, activityPrefix+"%",
			clause.Column{Name: "value"}, activity, time.Now().Add(-activityTTL)).Count(&n).Error
	return n != 0, err
}
