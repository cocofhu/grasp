package preview

import (
	"context"
	"errors"
	"time"

	"github.com/rs/zerolog/log"
	"gorm.io/gorm"

	previewschema "github.com/cocofhu/grasp/plugins/preview/schema"
)

func (s *Service) failAttempt(id uint, attempt string) {
	ctx, cancel := context.WithTimeout(s.background, 5*time.Second)
	defer cancel()
	s.db.WithContext(ctx).Model(&previewschema.PreviewShot{}).
		Where("registration_id = ? AND attempt = ? AND lease_until > 0", id, attempt).
		Updates(map[string]any{"failed": true, "lease_until": 0})
}

// Reclaim expired work only for a registration that is still active. A live
// worker, completed attempt, manual clear or newer registration always wins.
func (s *Service) resumeInterrupted(ctx context.Context) error {
	if s.opts.Allocation == nil || s.shots == nil || s.blobs == nil {
		return nil
	}
	var rows []previewschema.PreviewShot
	db := s.db.WithContext(ctx)
	// Retired rows awaiting storage retries must not occupy recovery slots.
	live := db.Model(&previewschema.SessionPreviewPort{}).Select("id")
	if err := db.Where("lease_until > 0 AND lease_until <= ? AND registration_id IN (?)", time.Now().Unix(), live).
		Order("lease_until, registration_id").Limit(cap(s.shots)).Find(&rows).Error; err != nil {
		return err
	}
	for _, row := range rows {
		reg, err := s.findPreview(db.Where("id = ?", row.RegistrationID))
		if err != nil {
			return err
		}
		if reg == nil {
			// Removed since the scan. The next maintenance pass will collect it.
			continue
		}
		if err := s.startShot(ctx, *reg, &row); err != nil {
			if !errors.Is(err, errShot) && !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			s.failAttempt(row.RegistrationID, row.Attempt)
		}
	}
	return nil
}

func (s *Service) maintain(ctx context.Context) error {
	if s.db == nil {
		return nil
	}
	expired := s.db.WithContext(ctx).Where("expires_at <= ?", time.Now().Unix()).Delete(&previewschema.PreviewAccessGrant{}).Error
	var cleanup error
	if s.blobs != nil {
		cleanup = errors.Join(s.sweepDue(ctx, s.db), s.collectRetired(ctx, 0))
	}
	return errors.Join(expired, cleanup, s.resumeInterrupted(ctx))
}

func (s *Service) runMaintenance(done chan<- struct{}) {
	defer close(done)
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	for {
		ctx, cancel := context.WithTimeout(s.background, 20*time.Second)
		err := s.maintain(ctx)
		cancel()
		if err != nil && s.background.Err() == nil {
			log.Warn().Err(err).Msg("preview maintenance will retry")
		}
		select {
		case <-s.background.Done():
			return
		case <-tick.C:
		}
	}
}
