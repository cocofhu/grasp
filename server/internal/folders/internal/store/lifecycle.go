package store

import (
	"context"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/repository"
)

// LockSessionSpace serializes session publication with workspace removal.
// SQLite ignores FOR UPDATE, so reserve its writer before reading the row.
func (s *Store) LockSessionSpace(ctx context.Context, folderID, id string) (TaskSpace, error) {
	db := s.dbFor(ctx)
	if db.Name() == string(config.DatabaseDriverSQLite) {
		if err := db.Model(&TaskSpace{}).Where("folder_id = ? AND id = ?", folderID, id).
			UpdateColumn("revision", gorm.Expr("revision")).Error; err != nil {
			return TaskSpace{}, err
		}
	}
	var row TaskSpace
	err := db.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("folder_id = ? AND id = ?", folderID, id).Take(&row).Error
	return row, err
}

// SetHidden only updates presentation. Checkout and setup writers use the
// workspace revision and must be able to finish while it is hidden.
func (s *Store) SetHidden(ctx context.Context, t TaskSpace, hidden bool) error {
	return s.dbFor(ctx).Model(&TaskSpace{}).Where("folder_id = ? AND id = ? AND removal_id = ?", t.FolderID, t.ID, "").
		UpdateColumn("hidden", hidden).Error
}

func requireChanged(result *gorm.DB, count int) error {
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != int64(count) {
		return changed()
	}
	return nil
}

// pruneCatalog keeps the original clone descriptors and ordering for every
// project still selected anywhere, including unfinished or hidden spaces.
func pruneCatalog(tx *gorm.DB, f Folder) (Folder, error) {
	var spaces []TaskSpace
	if err := tx.Select("repos").Where("folder_id = ?", f.ID).Find(&spaces).Error; err != nil {
		return Folder{}, err
	}
	used := make(map[string]bool)
	for _, space := range spaces {
		for _, repo := range space.Repos {
			used[repo.ProjectID] = true
		}
	}
	repos := make([]repository.SessionRepo, 0, len(f.Repos))
	scripts := make(map[string]string)
	for _, repo := range f.Repos {
		if used[repo.ProjectID] {
			repo.Position = len(repos)
			repos = append(repos, repo)
			if script := f.SetupScripts[repo.ProjectID]; script != "" {
				scripts[repo.ProjectID] = script
			}
		}
	}
	next := f
	next.Repos, next.SetupScripts, next.Revision = repos, scripts, f.Revision+1
	change := tx.Model(&Folder{}).Where("id = ? AND owner = ? AND revision = ?", f.ID, f.Owner, f.Revision).
		Select("Repos", "SetupScripts", "Revision").Updates(&next)
	return next, requireChanged(change, 1)
}

// SaveSelection releases references to excluded members together with
// recording the remaining members. Publish the new revisions only on commit.
func (s *Store) SaveSelection(ctx context.Context, f *Folder, t *TaskSpace) error {
	var updated Folder
	next := *t
	err := s.dbFor(ctx).Transaction(func(tx *gorm.DB) error {
		if err := saveProgress(tx, &next); err != nil {
			return err
		}
		var err error
		updated, err = pruneCatalog(tx, *f)
		return err
	})
	if err == nil {
		*f, t.Revision = updated, next.Revision
	}
	return err
}

// BeginRemoval fences checkout changes and the creation of new descendants
// before any destructive I/O. No database lock is held during sandbox calls.
func (s *Store) BeginRemoval(ctx context.Context, f *Folder, spaces []TaskSpace, plan string) error {
	err := s.dbFor(ctx).Transaction(func(tx *gorm.DB) error {
		change := tx.Model(&Folder{}).Where("id = ? AND owner = ? AND revision = ?", f.ID, f.Owner, f.Revision).
			Update("revision", f.Revision+1)
		if err := requireChanged(change, 1); err != nil {
			return err
		}
		for _, space := range spaces {
			change := tx.Model(&TaskSpace{}).
				Where("folder_id = ? AND id = ? AND revision = ? AND removal_id = ?", f.ID, space.ID, space.Revision, "").
				Updates(map[string]any{"removal_id": plan, "revision": space.Revision + 1})
			if err := requireChanged(change, 1); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil {
		f.Revision++
	}
	return err
}

// FinishRemoval atomically removes the selected rows from normal queries,
// reparents only their surviving direct children, and releases project claims.
func (s *Store) FinishRemoval(ctx context.Context, f *Folder, ids []string, plan string) error {
	var updated Folder
	err := s.dbFor(ctx).Transaction(func(tx *gorm.DB) error {
		remove := tx.Where("folder_id = ? AND id IN ? AND id <> ? AND removal_id = ?", f.ID, ids, f.DefaultSpaceID, plan).
			Delete(&TaskSpace{})
		if err := requireChanged(remove, len(ids)); err != nil {
			return err
		}
		if err := tx.Model(&TaskSpace{}).Where("folder_id = ? AND parent_id IN ?", f.ID, ids).
			Update("parent_id", f.DefaultSpaceID).Error; err != nil {
			return err
		}
		var err error
		updated, err = pruneCatalog(tx, *f)
		return err
	})
	if err == nil {
		*f = updated
	}
	return err
}
