package preview

import (
	"bytes"
	"context"
	"io"
	"time"

	"gorm.io/gorm"

	previewschema "github.com/cocofhu/grasp/plugins/preview/schema"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

type trackedUploads interface {
	PutTracked(context.Context, io.Reader, blob.Meta, func(blob.Ref) error) (blob.Ref, error)
}

// Reserve each new file before upload. The grace period exceeds the entire
// capture timeout. Until publication succeeds all three objects are garbage.
func (s *Service) putShotFile(ctx context.Context, project string, data []byte) (blob.Ref, error) {
	reserve := func(ref blob.Ref) error {
		return s.db.WithContext(ctx).Create(&previewschema.PreviewShotCleanup{
			FileID: ref.ID(), ProjectID: project, DeleteAfter: time.Now().Add(2 * time.Minute).Unix(),
		}).Error
	}
	meta := blob.Meta{MimeType: "image/webp", Size: int64(len(data))}
	if store, ok := s.blobs.(trackedUploads); ok {
		return store.PutTracked(ctx, bytes.NewReader(data), meta, reserve)
	}
	// Transient in-memory stores allocate their reference during Put.
	ref, err := s.blobs.Put(ctx, bytes.NewReader(data), meta)
	if err == nil {
		if err = reserve(ref); err != nil {
			_ = s.blobs.Delete(ctx, ref)
		}
	}
	return ref, err
}

func fileIDs(files []blob.Ref) []string {
	ids := make([]string, 0, len(files))
	for _, file := range files {
		ids = append(ids, file.ID())
	}
	return ids
}

func retireFiles(tx *gorm.DB, shot previewschema.PreviewShot) error {
	if len(shot.Files) == 0 {
		return nil
	}
	rows := make([]previewschema.PreviewShotCleanup, 0, len(shot.Files))
	for _, ref := range shot.Files {
		rows = append(rows, previewschema.PreviewShotCleanup{FileID: ref.ID(), ProjectID: shot.ProjectID})
	}
	return tx.Create(&rows).Error
}

// Never infer an upload's final status from a failed commit response. Only
// objects still in the cleanup table are eligible for removal.
func commitFiles(tx *gorm.DB, files []blob.Ref, old previewschema.PreviewShot) error {
	result := tx.Where("file_id IN ? AND project_id = ? AND delete_after > ?", fileIDs(files), old.ProjectID, time.Now().Unix()).
		Delete(&previewschema.PreviewShotCleanup{})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != int64(len(shotSizes)) {
		return errShot
	}
	return retireFiles(tx, old)
}

func (s *Service) sweepFiles(files []blob.Ref) {
	if len(files) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(s.background, 10*time.Second)
	defer cancel()
	_ = s.sweepDue(ctx, s.db.Where("file_id IN ?", fileIDs(files)))
}

func (s *Service) sweepDue(ctx context.Context, query *gorm.DB) error {
	if s.blobs == nil {
		return errShot
	}
	var rows []previewschema.PreviewShotCleanup
	db := s.db.WithContext(ctx)
	now := time.Now().Unix()
	return query.WithContext(ctx).Where("delete_after <= ?", now).FindInBatches(&rows, 50, func(_ *gorm.DB, _ int) error {
		for _, row := range rows {
			// A concurrent publication may have removed this stale candidate.
			// Make the decision durable before touching external storage.
			if row.DeleteAfter != 0 {
				claimed := db.Model(&row).Where("delete_after = ?", row.DeleteAfter).Update("delete_after", 0)
				if claimed.Error != nil {
					return claimed.Error
				}
				if claimed.RowsAffected == 0 {
					continue
				}
			}
			ref, err := blob.ParseRef(blob.MakeRef(row.FileID).String())
			if err != nil {
				return err
			}
			if err := s.blobs.Delete(ctx, ref); err != nil {
				return err
			}
			if err := db.Delete(&row).Error; err != nil {
				return err
			}
		}
		return nil
	}).Error
}
