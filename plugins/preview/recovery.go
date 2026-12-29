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

// The maintenance loop alone owns these cursors. A restart simply scans
// from the beginning. Retry eligibility is always recorded in the database.
type cleanupProgress struct {
	fileID         string
	registrationID uint
	retiredFirst   bool
}

func (s *Service) maintain(ctx context.Context) error {
	if s.db == nil {
		return nil
	}
	expired := s.db.WithContext(ctx).Where("expires_at <= ?", time.Now().Unix()).Delete(&previewschema.PreviewAccessGrant{}).Error
	// Recover live work before a batch of slow deletes can use up the pass.
	resumed := s.resumeInterrupted(ctx)
	if s.blobs == nil {
		return errors.Join(expired, resumed)
	}
	// Alternate queues so either gets a fresh budget after an interrupted pass.
	first := func() error { return s.sweepDueFrom(ctx, s.db, &s.cleanup.fileID) }
	second := func() error { return s.purgeShotsFrom(ctx, s.retiredShots(ctx), &s.cleanup.registrationID) }
	if s.cleanup.retiredFirst {
		first, second = second, first
	}
	s.cleanup.retiredFirst = !s.cleanup.retiredFirst
	err := errors.Join(expired, resumed, first())
	if cause := ctx.Err(); cause != nil {
		if errors.Is(err, cause) {
			return err
		}
		return errors.Join(err, cause)
	}
	return errors.Join(err, second())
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
