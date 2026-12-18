package store

import (
	"context"
	"errors"
	"net/http"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/database"
)

type Store struct{ db database.Handle }

func New(db *gorm.DB) *Store { return &Store{db: database.NewHandle(db)} }

func (s *Store) dbFor(ctx context.Context) *gorm.DB {
	return s.db.For(ctx).WithContext(ctx)
}

func (s *Store) Folder(ctx context.Context, user, folderID string) (Folder, error) {
	var row Folder
	err := s.dbFor(ctx).Where("owner = ? AND id = ?", user, folderID).Take(&row).Error
	return row, err
}

func (s *Store) Folders(ctx context.Context, user string) ([]Folder, error) {
	var rows []Folder
	err := s.dbFor(ctx).Where("owner = ?", user).Order("personal DESC, created_at, id").Find(&rows).Error
	return rows, err
}

func (s *Store) Space(ctx context.Context, folderID, spaceID string) (TaskSpace, error) {
	var row TaskSpace
	err := s.dbFor(ctx).Where("folder_id = ? AND id = ?", folderID, spaceID).Take(&row).Error
	return row, err
}

func (s *Store) Spaces(ctx context.Context, folders []string) ([]TaskSpace, error) {
	var rows []TaskSpace
	err := s.dbFor(ctx).Where("folder_id IN ?", folders).Order("created_at, id").Find(&rows).Error
	return rows, err
}

func (s *Store) ByRequest(ctx context.Context, folderID, requestID string) (TaskSpace, bool, error) {
	var row TaskSpace
	err := s.dbFor(ctx).Unscoped().Where("folder_id = ? AND request_id = ?", folderID, requestID).Take(&row).Error
	if err == nil && (row.DeletedAt.Valid || row.RemovalID != "") {
		return TaskSpace{}, false, changed()
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return TaskSpace{}, false, nil
	}
	return row, err == nil, err
}

func changed() error {
	return apperr.New(http.StatusConflict, apperr.RequestConflict, "workspace changed. Refresh and retry", nil)
}

// Create inserts both records atomically. The unique key also protects first
// use by multiple server processes.
func (s *Store) Create(ctx context.Context, folder Folder, root TaskSpace) (Folder, error) {
	var result Folder
	err := s.dbFor(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&folder).Error; err != nil {
			return err
		}
		if err := tx.Where("owner = ? AND request_id = ?", folder.Owner, folder.RequestID).Take(&result).Error; err != nil {
			return err
		}
		if result.Digest != folder.Digest {
			return changed()
		}
		if result.ID == folder.ID {
			return tx.Create(&root).Error
		}
		return nil
	})
	return result, err
}

// AddSpace serializes clone catalog changes via optimistic concurrency,
// independently of agents editing files in an existing checkout.
func (s *Store) AddSpace(ctx context.Context, f *Folder, t *TaskSpace) error {
	return s.dbFor(ctx).Transaction(func(tx *gorm.DB) error {
		change := tx.Model(&Folder{}).Where("id = ? AND owner = ? AND revision = ?", f.ID, f.Owner, f.Revision).
			Select("Repos", "Revision").Updates(&Folder{Repos: f.Repos, Revision: f.Revision + 1})
		if change.Error != nil {
			return change.Error
		}
		if change.RowsAffected != 1 {
			return changed()
		}
		return tx.Create(t).Error
	})
}

func (s *Store) SaveProgress(ctx context.Context, t *TaskSpace) error {
	return saveProgress(s.dbFor(ctx), t)
}

func saveProgress(db *gorm.DB, t *TaskSpace) error {
	next := t.Revision + 1
	change := db.Model(&TaskSpace{}).Where("id = ? AND folder_id = ? AND revision = ? AND removal_id = ?", t.ID, t.FolderID, t.Revision, "").
		Select("Repos", "Revision", "Ready").Updates(&TaskSpace{Repos: t.Repos, Revision: next, Ready: t.Ready})
	if change.Error != nil {
		return change.Error
	}
	if change.RowsAffected != 1 {
		return changed()
	}
	t.Revision = next
	return nil
}

func (s *Store) Existing(ctx context.Context, user, requestID string) (Folder, bool, error) {
	var row Folder
	r := s.dbFor(ctx).Where("owner = ? AND request_id = ?", user, requestID).Limit(1).Find(&row)
	return row, r.RowsAffected == 1, r.Error
}
