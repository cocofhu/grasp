// Package projects owns the repository catalog and workspace lifetime.
package projects

import (
	"context"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"
	"github.com/cocofhu/grasp/plugins/projects/lifecycle"
	"github.com/cocofhu/grasp/plugins/projects/repositories"
	workspaces "github.com/cocofhu/grasp/plugins/projects/workspaces"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
)

type Storage interface{ Database() *gorm.DB }
type Credentials interface {
	ResolveGitValue(string) (envauth.GitCredentialValue, bool)
}
type Service struct {
	creator      workspaces.WorkspaceCreator
	db           *gorm.DB
	Repositories *repositories.Service
	resolve      envauth.GitCredentialFunc
}

func New(ctx context.Context, storage Storage, credentials Credentials) (*Service, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	db := storage.Database()
	locks := lifecycle.NewRepositoryLifecycle(db, repositories.NewRows(db), workspaces.NewRepositoryReferences(db))
	return &Service{db: db, Repositories: repositories.New(db, credentials.ResolveGitValue, locks), resolve: credentials.ResolveGitValue}, nil
}

// Open connects workspace execution only after the sandbox can be acquired.
func (s *Service) Open(acquire api.Acquire) *workspaces.Service {
	return workspaces.New(s.db, s.Repositories, acquire, s.resolve)
}

func (s *Service) Lookup(id string) (url, name, email, credentialID string, ok bool) {
	repo, err := s.Repositories.Get(id)
	if err != nil || repo == nil {
		return "", "", "", "", false
	}
	return repo.RepoURL, repo.CommitName, repo.CommitEmail, repo.CredentialID, true
}
