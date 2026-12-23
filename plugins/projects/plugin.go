package projects

import (
	"context"

	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/projects/repositories"
)

type Inputs struct {
	Context     context.Context
	Storage     Storage     `cap:"storage"`
	Credentials Credentials `cap:"agent"`
}

type Outputs struct {
	Service      *Service
	Repositories *repositories.Service
}

func Register(_ registry.Env, in Inputs) (Outputs, error) {
	s, err := New(in.Context, in.Storage, in.Credentials)
	if err != nil {
		return Outputs{}, err
	}
	return Outputs{Service: s, Repositories: s.Repositories}, nil
}
