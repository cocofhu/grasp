package preview

import (
	"context"

	"gorm.io/gorm"

	previewschema "github.com/cocofhu/grasp/plugins/preview/schema"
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

func (s *Service) collectRetired(ctx context.Context, id uint) error {
	db := s.db.WithContext(ctx)
	live := db.Model(&previewschema.SessionPreviewPort{}).Select("id")
	query := db.Where("registration_id NOT IN (?)", live)
	if id != 0 {
		query = query.Where("registration_id = ?", id)
	}
	return s.purgeShots(ctx, query)
}

func (s *Service) purgeShots(ctx context.Context, query *gorm.DB) error {
	var rows []previewschema.PreviewShot
	return query.FindInBatches(&rows, 100, func(_ *gorm.DB, _ int) error {
		for _, row := range rows {
			for _, ref := range row.Files {
				if s.blobs == nil {
					return errShot
				}
				if err := s.blobs.Delete(ctx, ref); err != nil {
					return err
				}
			}
			if err := s.db.WithContext(ctx).Where("registration_id = ? AND project_id = ? AND version = ?", row.RegistrationID, row.ProjectID, row.Version).
				Delete(&previewschema.PreviewShot{}).Error; err != nil {
				return err
			}
		}
		return nil
	}).Error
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
	if err := s.purgeShots(ctx, db.Where("project_id = ?", project)); err != nil {
		return err
	}
	if s.blobs != nil {
		if err := s.sweepDue(ctx, db.Where("project_id = ?", project)); err != nil {
			return err
		}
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
