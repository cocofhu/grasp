package projects

import (
	"context"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"
	"github.com/cocofhu/grasp/plugins/projects/repositories"
	workspaces "github.com/cocofhu/grasp/plugins/projects/workspaces"
	changesapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes"
)

type Inputs struct {
	Context     context.Context
	Storage     Storage     `cap:"storage"`
	Credentials Credentials `cap:"agent"`
}

type Outputs struct {
	Service      *Service
	Repositories *repositories.Service                             `cap:"projects.repositories"`
	LockSpace    func(*gorm.DB, string) error                      `cap:"projects.lock-space"`
	Members      func(*gorm.DB, string) ([]changesapi.Repo, error) `cap:"projects.members"`
	Lookup       envauth.RepositoryLookup                          `cap:"projects.lookup"`
}

func Register(_ registry.Env, in Inputs) (Outputs, error) {
	s, err := New(in.Context, in.Storage, in.Credentials)
	if err != nil {
		return Outputs{}, err
	}
	return Outputs{
		Service: s, Repositories: s.Repositories, Lookup: s.Lookup,
		LockSpace: workspaces.LockSpace, Members: workspaces.ReadyMembers,
	}, nil
}
