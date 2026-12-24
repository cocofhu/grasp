package app

import (
	"gorm.io/gorm"

	changesapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes"
)

// Owners locks the task space only while persisting comparison metadata.
type Owners struct {
	LockSpace func(tx *gorm.DB, id string) error
	Members   func(db *gorm.DB, id string) ([]changesapi.Repo, error)
}

func (s *Service) currentScope(db *gorm.DB, scope changesapi.Scope) (changesapi.Scope, error) {
	if s.owners.Members == nil {
		return scope, nil
	}
	repos, err := s.owners.Members(db, scope.SpaceID)
	scope.Repos = repos
	return scope, err
}
