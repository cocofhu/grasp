package app

import (
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/workspacechanges/api"
)

// Owners locks the task space only while persisting comparison metadata.
type Owners struct {
	LockSpace func(tx *gorm.DB, id string) error
	Members   func(db *gorm.DB, id string) ([]api.Repo, error)
}

func (s *Service) currentScope(db *gorm.DB, scope api.Scope) (api.Scope, error) {
	if s.owners.Members == nil {
		return scope, nil
	}
	repos, err := s.owners.Members(db, scope.OwnerID)
	scope.Repos = repos
	return scope, err
}
