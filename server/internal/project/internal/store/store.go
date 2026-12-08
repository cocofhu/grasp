package store

import (
	"errors"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	"gorm.io/gorm"
)

type Store struct {
	db *gorm.DB
}

func New(db *gorm.DB) *Store { return &Store{db: db} }

func (s *Store) List() ([]Project, error) {
	var rows []Project
	err := s.db.Find(&rows).Error
	return rows, err
}

func (s *Store) Get(id string) (Project, bool, error) {
	var row Project
	err := s.db.Where("id = ?", id).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return row, false, nil
	}
	return row, err == nil, err
}

func (s *Store) NameTaken(name, exceptID string) bool {
	var n int64
	s.db.Model(&Project{}).Where("name = ? AND id <> ?", name, exceptID).Count(&n)
	return n > 0
}

func (s *Store) Exists(id string) (bool, error) {
	var n int64
	err := s.db.Model(&Project{}).Where("id = ?", id).Count(&n).Error
	return n != 0, err
}

func (s *Store) Create(row *Project) error { return s.db.Create(row).Error }

func (s *Store) Save(row *Project) error { return s.db.Save(row).Error }

func (s *Store) Delete(id string) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		var defs []models.WorkflowDef
		if err := tx.Select("id", "defaults").Find(&defs).Error; err != nil {
			return err
		}
		for _, def := range defs {
			if def.Defaults == nil {
				continue
			}
			kept := make([]models.RepoChoice, 0, len(def.Defaults.Repos))
			for _, r := range def.Defaults.Repos {
				if r.ProjectID != id {
					kept = append(kept, r)
				}
			}
			if len(kept) == len(def.Defaults.Repos) {
				continue
			}
			next := *def.Defaults
			next.Repos = kept
			if err := tx.Model(&models.WorkflowDef{}).Where("id = ?", def.ID).Select("Defaults").Updates(&models.WorkflowDef{Defaults: &next}).Error; err != nil {
				return err
			}
		}
		return tx.Delete(&Project{}, "id = ?", id).Error
	})
}

func (s *Store) Touch(id string) {
	now := time.Now()
	s.db.Model(&Project{}).Where("id = ?", id).UpdateColumn("last_used_at", &now)
}
