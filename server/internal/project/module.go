// Package project assembles the workspace's repository catalog.
package project

import (
	"github.com/cocofhu/grasp/internal/envauth"
	"github.com/cocofhu/grasp/internal/project/api"
	"github.com/cocofhu/grasp/internal/project/internal/app"
	"github.com/cocofhu/grasp/internal/project/internal/store"
	"github.com/cocofhu/grasp/internal/repository"
	"gorm.io/gorm"
)

type Service = app.Service

func New(db *gorm.DB, resolve envauth.GitCredentialFunc, clearWorkflowDefaults func(*gorm.DB, string) error) *Service {
	return app.New(store.New(db, clearWorkflowDefaults), resolve)
}

func NewRowDeletion(db *gorm.DB) api.RowDeletion { return store.New(db, nil) }

func FromProject(p *api.Project, branch string, position int) repository.SessionRepo {
	return app.FromProject(p, branch, position)
}

func ValidateSessionRepos(repos []repository.SessionRepo) error {
	return app.ValidateSessionRepos(repos)
}
