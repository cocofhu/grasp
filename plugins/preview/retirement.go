package preview

import (
	"context"
	"errors"

	"gorm.io/gorm"

	previewschema "github.com/cocofhu/grasp/plugins/preview/schema"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

// CollectRetired retries cleanup on startup and after chat removal. The
// preview module writes only its own tables, outside conversation transactions.
// A crash after removing a route leaves the durable file references for retry.
func (s *Service) CollectRetired(ctx context.Context) error {
	if s.opts.Sessions == nil {
		return errMissingSessions
	}
	kept := s.opts.Sessions.RetainedSessionIDs(ctx)
	if err := s.db.WithContext(ctx).Where("session_id NOT IN ?", kept).Delete(&previewschema.SessionPreviewPort{}).Error; err != nil {
		return err
	}
	return s.collectRetired(ctx, 0)
}

func (s *Service) retiredShots(ctx context.Context) *gorm.DB {
	db := s.db.WithContext(ctx)
	live := db.Model(&previewschema.SessionPreviewPort{}).Select("id")
	return db.Where("registration_id NOT IN (?)", live)
}

func (s *Service) collectRetired(ctx context.Context, id uint) error {
	query := s.retiredShots(ctx)
	if id != 0 {
		query = query.Where("registration_id = ?", id)
	}
	return s.purgeShots(ctx, query)
}

func (s *Service) purgeShots(ctx context.Context, query *gorm.DB) error {
	return s.purgeShotsFrom(ctx, query, new(uint))
}

func (s *Service) purgeShotsFrom(ctx context.Context, query *gorm.DB, after *uint) error {
	primary := func(row previewschema.PreviewShot) uint { return row.RegistrationID }
	return cleanupRows(ctx, query, 100, after, primary, func(row previewschema.PreviewShot) error {
		if len(row.Files) > 0 && s.blobs == nil {
			return errShot
		}
		var pending []blob.Ref
		var failures []error
		for _, ref := range row.Files {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := s.deleteShotFile(ctx, ref); err != nil {
				pending = append(pending, ref)
				failures = append(failures, err)
			}
		}
		match := s.db.WithContext(ctx).Where("registration_id = ? AND project_id = ? AND version = ?", row.RegistrationID, row.ProjectID, row.Version)
		if len(pending) == 0 {
			return match.Delete(&previewschema.PreviewShot{}).Error
		}
		if len(pending) < len(row.Files) {
			// Do not overwrite a newer version or a concurrent cleaner's progress.
			err := match.Model(&previewschema.PreviewShot{}).Where(&previewschema.PreviewShot{Files: row.Files}).
				Select("Files").Updates(&previewschema.PreviewShot{Files: pending}).Error
			failures = append(failures, err)
		}
		return errors.Join(failures...)
	})
}

// RetireProject invalidates public addresses and authenticated browser grants
// together. Purges retain durable file references until storage confirms removal.
func (s *Service) RetireProject(ctx context.Context, project string, sessions []string, purge bool) error {
	db := s.db.WithContext(ctx)
	if len(sessions) > 0 {
		if err := db.Transaction(func(tx *gorm.DB) error {
			query := tx.Model(&previewschema.SessionPreviewPort{}).Where("session_id IN ?", sessions)
			if err := tx.Where("registration_id IN (?)", query.Select("id")).Delete(&previewschema.PreviewAccessGrant{}).Error; err != nil {
				return err
			}
			if !purge {
				return tx.Model(&previewschema.SessionPreviewPort{}).Where("session_id IN ?", sessions).
					Updates(map[string]any{"expose_key": nil, "healthy": false}).Error
			}
			return tx.Where("session_id IN ?", sessions).Delete(&previewschema.SessionPreviewPort{}).Error
		}); err != nil {
			return err
		}
	}
	if !purge {
		return nil
	}
	cleanup := s.purgeShots(ctx, db.Where("project_id = ?", project))
	if s.blobs != nil {
		cleanup = errors.Join(cleanup, s.sweepDue(ctx, db.Where("project_id = ?", project)))
	}
	if cleanup != nil {
		return cleanup
	}
	var pending int64
	if err := db.Model(&previewschema.PreviewShotCleanup{}).Where("project_id = ?", project).Count(&pending).Error; err != nil {
		return err
	}
	if pending > 0 {
		// Unpublished files can still be in flight until their grace period expires.
		return errShot
	}
	return db.Where("project_id = ?", project).Delete(&previewschema.PreviewPolicy{}).Error
}
