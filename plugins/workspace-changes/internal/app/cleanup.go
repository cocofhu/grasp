package app

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/plugins/storage/database"
	"github.com/cocofhu/grasp/plugins/storage/filestore"
	"github.com/cocofhu/grasp/plugins/storage/sqlutil"
	"github.com/cocofhu/grasp/plugins/workspace-changes/internal/store"
)

func archiveTime(db *gorm.DB) (time.Time, error) {
	var millis int64
	if err := db.Raw("SELECT " + sqlutil.ClockMillis(db)).Scan(&millis).Error; err != nil {
		return time.Time{}, err
	}
	return time.UnixMilli(millis).UTC(), nil
}

// SQL NULL permanently transfers an expired directory to cleanup. A crash
// after claiming it leaves a retryable record, never a publishable archive.
func publishArchive(tx *gorm.DB, id string) error {
	result := tx.Where("ready_at IS NOT NULL").Delete(&store.WorkspaceChangeGarbage{ID: id})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return errors.New("workspace archive is no longer staged")
	}
	return nil
}

func claimArchive(db *gorm.DB, entry store.WorkspaceChangeGarbage, cutoff time.Time) (bool, error) {
	if entry.ReadyAt.IsZero() {
		// A previous collector claimed this directory. Removal is idempotent.
		return true, nil
	}
	res := db.Model(&entry).Where("ready_at <= ?", cutoff).UpdateColumn("ready_at", nil)
	return res.RowsAffected == 1, res.Error
}

// A publisher has a bounded capture context. An uncommitted directory can
// be reclaimed after that context even if the server crashed before aborting.
func (s *Service) stageArchive(ctx context.Context, id string) (context.Context, error) {
	// Commit the cleanup record before writing files so a rollback of the
	// publishing transaction cannot orphan them.
	db := s.db.For(database.WithTx(ctx, nil))
	files, err := filestore.FromDB(db)
	if err != nil {
		return nil, err
	}
	now, err := archiveTime(db.WithContext(ctx))
	if err != nil {
		return nil, err
	}
	entry := store.WorkspaceChangeGarbage{ID: id, ReadyAt: now.Add(5 * time.Minute)}
	if err := db.WithContext(ctx).Create(&entry).Error; err != nil {
		return nil, err
	}
	scoped, err := files.PrepareWorkspaceArchive(ctx, id)
	if err != nil {
		s.abandonArchive(ctx, id)
	}
	return scoped, err
}

func (s *Service) abandonArchive(ctx context.Context, id string) {
	// The queue entry lives outside the transaction being abandoned.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(database.WithTx(ctx, nil)), 2*time.Second)
	defer cancel()
	if err := s.db.For(ctx).WithContext(ctx).Model(&store.WorkspaceChangeGarbage{}).
		Where("id = ?", id).UpdateColumn("ready_at", nil).Error; err != nil {
		log.Warn().Err(err).Str("archive", id).Msg("schedule workspace archive cleanup")
	}
}

func retireArchives(tx *gorm.DB, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	now, err := archiveTime(tx)
	if err != nil {
		return err
	}
	entries := make([]store.WorkspaceChangeGarbage, 0, len(ids))
	for _, id := range ids {
		if parsed, err := uuid.Parse(id); err == nil && parsed.String() == id {
			entries = append(entries, store.WorkspaceChangeGarbage{ID: id, ReadyAt: now})
		}
	}
	if len(entries) == 0 {
		return nil
	}
	return tx.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(&entries, 100).Error
}

// RunCleanup drains the SQL retirement queue on startup and periodically.
func (s *Service) RunCleanup(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for ctx.Err() == nil {
		if err := s.collectArchives(ctx); err != nil && ctx.Err() == nil {
			log.Warn().Err(err).Msg("collect workspace archives")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Service) collectArchives(ctx context.Context) error {
	db := s.db.For(ctx)
	files, err := filestore.FromDB(db)
	if err != nil {
		return err
	}
	cutoff, err := archiveTime(db.WithContext(ctx))
	if err != nil {
		return err
	}
	after := ""
	const batchSize = 100
	for ctx.Err() == nil {
		var entries []store.WorkspaceChangeGarbage
		if err := db.WithContext(ctx).Where("(ready_at IS NULL OR ready_at <= ?) AND id > ?", cutoff, after).
			Order("id").Limit(batchSize).Find(&entries).Error; err != nil {
			return err
		}
		for _, entry := range entries {
			claimed, err := claimArchive(db.WithContext(ctx), entry, cutoff)
			if err != nil {
				return err
			}
			if !claimed {
				continue
			}
			if err := files.RemoveWorkspaceArchive(ctx, entry.ID); err != nil {
				log.Warn().Err(err).Str("archive", entry.ID).Msg("remove workspace archive")
				continue
			}
			if err := db.WithContext(ctx).Where("ready_at IS NULL").Delete(&entry).Error; err != nil {
				return err
			}
		}
		if len(entries) < batchSize {
			break
		}
		after = entries[len(entries)-1].ID
	}
	return ctx.Err()
}

// RetireSpaces runs in the session owner's deletion transaction. Retire the
// packs as well as snapshot content, including packs added by later retries.
func RetireSpaces(tx *gorm.DB, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	scoped := func() *gorm.DB { return tx.Where("space_id IN ?", ids) }
	var baselines []store.WorkspaceChangeBaseline
	if err := scoped().Find(&baselines).Error; err != nil {
		return err
	}
	var snapshots []string
	if err := scoped().Model(&store.WorkspaceChangeSnapshot{}).Pluck("id", &snapshots).Error; err != nil {
		return err
	}
	if len(snapshots) > 0 {
		if err := tx.Where("snapshot_id IN ?", snapshots).Delete(&store.WorkspaceChangeContent{}).Error; err != nil {
			return err
		}
		if err := scoped().Delete(&store.WorkspaceChangeSnapshot{}).Error; err != nil {
			return err
		}
	}
	if err := scoped().Delete(&store.WorkspaceChangeBaseline{}).Error; err != nil {
		return err
	}
	for _, row := range baselines {
		snapshots = append(snapshots, row.ArchiveID)
		for _, tree := range row.Trees {
			if tree.ArchiveID != "" {
				snapshots = append(snapshots, tree.ArchiveID)
			}
		}
	}
	return retireArchives(tx, snapshots)
}
