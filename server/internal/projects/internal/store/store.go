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

func (s *Store) Project(ctx context.Context, user, projectID string) (Project, error) {
	var row Project
	err := s.dbFor(ctx).Where("owner = ? AND id = ?", user, projectID).Take(&row).Error
	return row, err
}

func (s *Store) Projects(ctx context.Context, user string) ([]Project, error) {
	var rows []Project
	err := s.dbFor(ctx).Where("owner = ?", user).Order("created_at DESC, id").Find(&rows).Error
	return rows, err
}

func (s *Store) Space(ctx context.Context, projectID, spaceID string) (TaskSpace, error) {
	var row TaskSpace
	err := s.dbFor(ctx).Where("project_id = ? AND id = ?", projectID, spaceID).Take(&row).Error
	return row, err
}

func (s *Store) Spaces(ctx context.Context, projects []string) ([]TaskSpace, error) {
	var rows []TaskSpace
	err := s.dbFor(ctx).Where("project_id IN ?", projects).Order("created_at, id").Find(&rows).Error
	return rows, err
}

func (s *Store) ByRequest(ctx context.Context, projectID, requestID string) (TaskSpace, bool, error) {
	var row TaskSpace
	err := s.dbFor(ctx).Unscoped().Where("project_id = ? AND request_id = ?", projectID, requestID).Take(&row).Error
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
func (s *Store) Create(ctx context.Context, project Project, root TaskSpace) (Project, error) {
	var result Project
	err := s.dbFor(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&project).Error; err != nil {
			return err
		}
		if err := tx.Where("owner = ? AND request_id = ?", project.Owner, project.RequestID).Take(&result).Error; err != nil {
			return err
		}
		if result.Digest != project.Digest {
			return changed()
		}
		if result.ID == project.ID {
			return tx.Create(&root).Error
		}
		return nil
	})
	return result, err
}

// AddSpace serializes clone catalog changes via optimistic concurrency,
// independently of agents editing files in an existing checkout.
func (s *Store) AddSpace(ctx context.Context, project *Project, t *TaskSpace) error {
	return s.dbFor(ctx).Transaction(func(tx *gorm.DB) error {
		change := tx.Model(&Project{}).Where("id = ? AND owner = ? AND revision = ?", project.ID, project.Owner, project.Revision).
			Select("Repos", "Revision").Updates(&Project{Repos: project.Repos, Revision: project.Revision + 1})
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
	change := db.Model(&TaskSpace{}).Where("id = ? AND project_id = ? AND revision = ? AND removal_id = ?", t.ID, t.ProjectID, t.Revision, "").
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

func (s *Store) Existing(ctx context.Context, user, requestID string) (Project, bool, error) {
	var row Project
	r := s.dbFor(ctx).Where("owner = ? AND request_id = ?", user, requestID).Limit(1).Find(&row)
	return row, r.RowsAffected == 1, r.Error
}

// Checkout serializes one checkout with exclusion and removal. Wait for the
// resident and resolve credentials before reserving the workspace. A stale
// caller must lose before it can create any files, even on SQLite.
func (s *Store) Checkout(ctx context.Context, t *TaskSpace, apply func()) error {
	next := *t
	err := s.dbFor(ctx).Transaction(func(tx *gorm.DB) error {
		current, err := s.LockSessionSpace(database.WithTx(ctx, tx), t.ProjectID, t.ID)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return changed()
		}
		if err != nil {
			return err
		}
		if current.RemovalID != "" || current.Revision != t.Revision {
			return changed()
		}
		apply()
		next = *t
		return saveProgress(tx, &next)
	})
	if err == nil {
		t.Revision = next.Revision
	}
	return err
}
