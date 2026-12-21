package workspace

import (
	"context"
	"crypto/rand"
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
	return l.maintain(row), nil
}

// TryTrack registers one owner across control planes. A nil release means
// another owner is still active. Only admission runs inside the transaction.
func (l *SandboxCapacityLock) TryTrack(ctx context.Context, activity string) (func(), error) {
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
		return nil, err
	}
	return l.maintain(row), nil
}

func (l *SandboxCapacityLock) maintain(row models.Setting) func() {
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
				if err := l.db.For(context.Background()).Model(&row).
					Where("updated_at >= ?", now.Add(-activityTTL)).Update("updated_at", now).Error; err != nil {
					log.Warn().Err(err).Msg("renew sandbox activity")
				}
			}
		}
	})
	return sync.OnceFunc(func() {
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
