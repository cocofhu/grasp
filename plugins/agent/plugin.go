package agent

import (
	"context"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/kernel/registry"
	agentcatalog "github.com/cocofhu/grasp/plugins/agent/catalog"
	credential "github.com/cocofhu/grasp/plugins/agent/credentials"
)

type Inputs struct {
	Context context.Context
	Config  *config.Config
	Storage Storage `cap:"storage"`
}

type Outputs struct {
	Service     *Service `cap:"agent"`
	Credentials *credential.Service
	Catalog     *agentcatalog.Service `cap:"agent.catalog"`
}

func Register(_ registry.Env, in Inputs) (Outputs, error) {
	s, err := New(in.Context, in.Config, in.Storage)
	if err != nil {
		return Outputs{}, err
	}
	return Outputs{Service: s, Credentials: s.Credentials, Catalog: s.Catalog}, nil
}
