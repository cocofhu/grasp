package preview

import (
	"bytes"
	"context"
	"errors"
	"io"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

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

// Reserve time in the maintenance pass for other files if one delete stalls.
func (s *Service) deleteShotFile(ctx context.Context, ref blob.Ref) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return s.blobs.Delete(ctx, ref)
}

// FindInBatches stops paging if its callback returns an error. Defer the
// first row error until the scan finishes so an unavailable object cannot
// block other projects or make the error grow with the size of the queue.
func cleanupRows[T any, K comparable](ctx context.Context, query *gorm.DB, size int, after *K, primary func(T) K, clean func(T) error) error {
	var start K
	if *after != start {
		query = query.Where(clause.Gt{Column: clause.PrimaryColumn, Value: *after})
	}
	var rows []T
	var firstErr error
	scanErr := query.WithContext(ctx).FindInBatches(&rows, size, func(_ *gorm.DB, _ int) error {
		for _, row := range rows {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := clean(row); err != nil && firstErr == nil {
				firstErr = err
			}
			// Resume at an interrupted row so a partially cleaned image set
			// can use the next pass to finish its other sizes.
			if err := ctx.Err(); err != nil {
				return err
			}
			*after = primary(row)
		}
		return nil
	}).Error
	if scanErr == nil {
		*after = start
	}
	return errors.Join(firstErr, scanErr)
}

func (s *Service) sweepDue(ctx context.Context, query *gorm.DB) error {
	return s.sweepDueFrom(ctx, query, new(string))
}

func (s *Service) sweepDueFrom(ctx context.Context, query *gorm.DB, after *string) error {
	if s.blobs == nil {
		return errShot
	}
	db := s.db.WithContext(ctx)
	due := query.WithContext(ctx).Where("delete_after <= ?", time.Now().Unix())
	primary := func(row previewschema.PreviewShotCleanup) string { return row.FileID }
	return cleanupRows(ctx, due, 50, after, primary, func(row previewschema.PreviewShotCleanup) error {
		// A concurrent publication may have removed this stale candidate.
		// Make the decision durable before touching external storage.
		if row.DeleteAfter != 0 {
			claimed := db.Model(&row).Where("delete_after = ?", row.DeleteAfter).Update("delete_after", 0)
			if claimed.Error != nil {
				return claimed.Error
			}
			if claimed.RowsAffected == 0 {
				return nil
			}
		}
		ref, err := blob.ParseRef(blob.MakeRef(row.FileID).String())
		if err != nil {
			return err
		}
		if err := s.deleteShotFile(ctx, ref); err != nil {
			return err
		}
		return db.Delete(&row).Error
	})
}
