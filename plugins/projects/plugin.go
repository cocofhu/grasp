package projects

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/kernel/registry"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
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
	WorkspaceCreate toolapi.Handler `cap:"projects.workspace-create"`
	Service         *Service
	Repositories    *repositories.Service                             `cap:"projects.repositories"`
	LockSpace       func(*gorm.DB, string) error                      `cap:"projects.lock-space"`
	Members         func(*gorm.DB, string) ([]changesapi.Repo, error) `cap:"projects.members"`
	Lookup          envauth.RepositoryLookup                          `cap:"projects.lookup"`
}

func Register(_ registry.Env, in Inputs) (Outputs, error) {
	s, err := New(in.Context, in.Storage, in.Credentials)
	if err != nil {
		return Outputs{}, err
	}
	return Outputs{
		WorkspaceCreate: s.workspaceCreate,
		Service:         s, Repositories: s.Repositories, Lookup: s.Lookup,
		LockSpace: workspaces.LockSpace, Members: workspaces.ReadyMembers,
	}, nil
}

type Bindings struct {
	Creator workspaces.WorkspaceCreator `cap:"agent-loop.project"`
}

// Connect binds the session-scoped checkout after the execution plugin registers.
func (o Outputs) Connect(in Bindings) error {
	if registry.IsNil(in.Creator) || o.Service.creator != nil {
		return errors.New("missing or duplicate workspace creator")
	}
	o.Service.creator = in.Creator
	return nil
}

func (s *Service) workspaceCreate(ctx context.Context, call toolapi.Invocation) (string, bool) {
	return workspaces.WorkspaceCreate(ctx, call, s.creator)
}
