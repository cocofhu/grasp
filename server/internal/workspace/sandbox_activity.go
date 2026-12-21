package workspace

import (
	"context"
	"crypto/rand"
	"sync"
	"time"

	"github.com/rs/zerolog/log"
	"gorm.io/gorm/clause"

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
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		ticker := time.NewTicker(activityTTL / 4)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case now := <-ticker.C:
				if err := l.db.For(context.Background()).Model(&row).Update("updated_at", now).Error; err != nil {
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
	}), nil
}

func (l *SandboxCapacityLock) Active(ctx context.Context, activity string) (bool, error) {
	var n int64
	err := l.db.For(ctx).Model(&models.Setting{}).
		Where("? LIKE ? AND ? = ? AND updated_at >= ?", clause.Column{Name: "key"}, activityPrefix+"%",
			clause.Column{Name: "value"}, activity, time.Now().Add(-activityTTL)).Count(&n).Error
	return n != 0, err
}
