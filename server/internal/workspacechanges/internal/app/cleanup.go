package app

import (
	"context"
	"time"

	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/filestore"
	"github.com/cocofhu/grasp/internal/workspacechanges/api"
	"github.com/cocofhu/grasp/internal/workspacechanges/internal/store"
	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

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
	entry := store.WorkspaceChangeGarbage{ID: id, ReadyAt: time.Now().UTC().Add(5 * time.Minute)}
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
		Where("id = ?", id).UpdateColumn("ready_at", time.Now().UTC()).Error; err != nil {
		log.Warn().Err(err).Str("archive", id).Msg("schedule workspace archive cleanup")
	}
}

func retireArchives(tx *gorm.DB, ids []string) error {
	entries := make([]store.WorkspaceChangeGarbage, 0, len(ids))
	for _, id := range ids {
		if parsed, err := uuid.Parse(id); err == nil && parsed.String() == id {
			entries = append(entries, store.WorkspaceChangeGarbage{ID: id, ReadyAt: time.Now().UTC()})
		}
	}
	if len(entries) == 0 {
		return nil
	}
	return tx.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(&entries, 100).Error
}

// RunCleanup drains the SQL retirement queue on startup and periodically.
func (s *Service) RunCleanup(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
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
	cutoff, after := time.Now().UTC(), ""
	const batchSize = 100
	for ctx.Err() == nil {
		var entries []store.WorkspaceChangeGarbage
		if err := db.WithContext(ctx).Where("ready_at <= ? AND id > ?", cutoff, after).
			Order("id").Limit(batchSize).Find(&entries).Error; err != nil {
			return err
		}
		for _, entry := range entries {
			if err := files.RemoveWorkspaceArchive(ctx, entry.ID); err != nil {
				log.Warn().Err(err).Str("archive", entry.ID).Msg("remove workspace archive")
				continue
			}
			if err := db.WithContext(ctx).Delete(&entry).Error; err != nil {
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
	scoped := func() *gorm.DB { return tx.Where("owner_kind = ? AND owner_id IN ?", api.SpaceOwner, ids) }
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
