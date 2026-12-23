// Package repositories assembles the repository catalog.
package repositories

import (
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	"github.com/cocofhu/grasp/plugins/projects/repositories/internal/app"
	"github.com/cocofhu/grasp/plugins/projects/repositories/internal/store"
)

type Service = app.Service

func New(db *gorm.DB, resolve envauth.GitCredentialFunc, lifecycle api.Lifecycle) *Service {
	return app.New(store.New(db), resolve, lifecycle)
}

func NewRows(db *gorm.DB) api.Rows { return store.New(db) }

func ValidateSessionRepos(repos []reporef.SessionRepo) error {
	return app.ValidateSessionRepos(repos)
}
