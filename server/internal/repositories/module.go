// Package repositories assembles the workspace's repository catalog.
package repositories

import (
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/envauth"
	"github.com/cocofhu/grasp/internal/repositories/api"
	"github.com/cocofhu/grasp/internal/repositories/api/reporef"
	"github.com/cocofhu/grasp/internal/repositories/internal/app"
	"github.com/cocofhu/grasp/internal/repositories/internal/store"
)

type Service = app.Service

func New(db *gorm.DB, resolve envauth.GitCredentialFunc, lifecycle api.Lifecycle) *Service {
	return app.New(store.New(db), resolve, lifecycle)
}

func NewRows(db *gorm.DB) api.Rows { return store.New(db) }

func FromRepository(p *api.Repository, branch string, position int) reporef.SessionRepo {
	return app.FromRepository(p, branch, position)
}

func ValidateSessionRepos(repos []reporef.SessionRepo) error {
	return app.ValidateSessionRepos(repos)
}
