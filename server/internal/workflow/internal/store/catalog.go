package store

import (
	"context"
	"time"

	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/repository"
	"github.com/cocofhu/grasp/internal/workflow/api"
	workflowgraph "github.com/cocofhu/grasp/internal/workflowgraph/models"
	"gorm.io/gorm"
)

type Store struct{ db database.Handle }

func New(db *gorm.DB) *Store { return &Store{db: database.NewHandle(db)} }

func (s *Store) InTransaction(run func(*Store) error) error {
	return s.db.For(context.Background()).Transaction(func(tx *gorm.DB) error { return run(New(tx)) })
}

func (s *Store) List() []api.Definition {
	var rows []WorkflowDef
	s.db.For(context.Background()).Order("updated_at desc").Find(&rows)
	return definitions(rows)
}

func (s *Store) Head(id string) (api.Definition, error) {
	var row WorkflowDef
	err := s.db.For(context.Background()).First(&row, "id = ?", id).Error
	return api.Definition(row), err
}

func (s *Store) NameExists(name, excludeID string) bool {
	var count int64
	q := s.db.For(context.Background()).Model(&WorkflowDef{}).Where("name = ?", name)
	if excludeID != "" {
		q = q.Where("id != ?", excludeID)
	}
	q.Count(&count)
	return count > 0
}

func (s *Store) Names() []string {
	var names []string
	s.db.For(context.Background()).Model(&WorkflowDef{}).Pluck("name", &names)
	return names
}

func (s *Store) Catalog() []api.Definition {
	var rows []WorkflowDef
	s.db.For(context.Background()).Select("id", "name", "description", "version", "published_version", "needs_repo", "show_on_home", "updated_at", "last_run_at").
		Order("updated_at desc, id asc").Find(&rows)
	return definitions(rows)
}

func definitions(rows []WorkflowDef) []api.Definition {
	if rows == nil {
		return nil
	}
	result := make([]api.Definition, len(rows))
	for i, row := range rows {
		result[i] = api.Definition(row)
	}
	return result
}

func (s *Store) Count() int64 {
	var count int64
	s.db.For(context.Background()).Model(&WorkflowDef{}).Count(&count)
	return count
}

func (s *Store) Variables(id string) []workflowgraph.WorkspaceVariable {
	var head WorkflowDef
	if err := s.db.For(context.Background()).Select("id", "defaults").First(&head, "id = ?", id).Error; err != nil || head.Defaults == nil {
		return nil
	}
	return head.Defaults.Variables
}

func (s *Store) SaveHead(head *api.Definition) error {
	return s.db.For(context.Background()).Save((*WorkflowDef)(head)).Error
}

// TouchLastRun records the start time in the caller's transaction.
func (s *Store) TouchLastRun(ctx context.Context, id string, now time.Time) error {
	return s.db.For(ctx).Model(&WorkflowDef{}).Where("id = ?", id).Update("last_run_at", now).Error
}

// ClearProjectDefaults removes the repository from each workflow in the caller's transaction.
func (s *Store) ClearProjectDefaults(ctx context.Context, id string) error {
	db := s.db.For(ctx)
	var defs []WorkflowDef
	if err := db.Select("id", "defaults").Find(&defs).Error; err != nil {
		return err
	}
	for _, def := range defs {
		if def.Defaults == nil {
			continue
		}
		kept := make([]repository.RepoChoice, 0, len(def.Defaults.Repos))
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
		if err := db.Model(&WorkflowDef{}).Where("id = ?", def.ID).Select("Defaults").Updates(&WorkflowDef{Defaults: &next}).Error; err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) FindAgentDefinitions(pattern string) ([]api.Definition, error) {
	var rows []WorkflowDef
	err := s.db.For(context.Background()).Where("graph LIKE ?", pattern).Find(&rows).Error
	return definitions(rows), err
}
