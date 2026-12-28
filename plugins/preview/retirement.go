package preview

import (
	"context"

	"gorm.io/gorm"

	conversationrecords "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	previewschema "github.com/cocofhu/grasp/plugins/preview/schema"
)

// CollectRetired retries cleanup on startup and after chat removal. The
// preview module writes only its own tables, outside conversation transactions.
// A crash after removing a route leaves the durable file references for retry.
func (s *Service) CollectRetired(ctx context.Context) error {
	kept := conversationrecords.NewRecords(s.db).RetainedSessionIDs(ctx)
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
