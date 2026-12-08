package store

import (
	"context"
	"errors"
	"time"

	"github.com/cocofhu/grasp/internal/database"
	"gorm.io/gorm"
)

type Store struct {
	db                    database.Handle
	clearWorkflowDefaults func(*gorm.DB, string) error
}

func New(db *gorm.DB, clearWorkflowDefaults func(*gorm.DB, string) error) *Store {
	return &Store{db: database.NewHandle(db), clearWorkflowDefaults: clearWorkflowDefaults}
}

func (s *Store) List() ([]Project, error) {
	var rows []Project
	err := s.db.For(context.Background()).Find(&rows).Error
	return rows, err
}

func (s *Store) Get(id string) (Project, bool, error) {
	var row Project
	err := s.db.For(context.Background()).Where("id = ?", id).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return row, false, nil
	}
	return row, err == nil, err
}

func (s *Store) NameTaken(name, exceptID string) bool {
	var n int64
	s.db.For(context.Background()).Model(&Project{}).Where("name = ? AND id <> ?", name, exceptID).Count(&n)
	return n > 0
}

func (s *Store) Exists(id string) (bool, error) {
	var n int64
	err := s.db.For(context.Background()).Model(&Project{}).Where("id = ?", id).Count(&n).Error
	return n != 0, err
}

func (s *Store) Create(row *Project) error {
	return s.db.For(context.Background()).Create(row).Error
}

func (s *Store) Save(row *Project) error {
	return s.db.For(context.Background()).Save(row).Error
}

func (s *Store) Delete(id string) error {
	return s.db.For(context.Background()).Transaction(func(tx *gorm.DB) error {
		if err := s.clearWorkflowDefaults(tx, id); err != nil {
			return err
		}
		return tx.Delete(&Project{}, "id = ?", id).Error
	})
}

func (s *Store) DeleteProject(ctx context.Context, id string) error {
	return s.db.For(ctx).Delete(&Project{}, "id = ?", id).Error
}

func (s *Store) Touch(id string) {
	now := time.Now()
	s.db.For(context.Background()).Model(&Project{}).Where("id = ?", id).UpdateColumn("last_used_at", &now)
}
