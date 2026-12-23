package identity

import (
	"context"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/kernel/registry"
)

type Inputs struct {
	Context context.Context
	Config  *config.Config
	Options Options
	Storage Storage `cap:"storage"`
}

type Outputs struct {
	Service         *Service                            `cap:"identity"`
	CheckMembership func(context.Context, string) error `cap:"identity.membership"`
}

func Register(env registry.Env, in Inputs) (Outputs, error) {
	s, err := New(in.Context, in.Config, in.Options, in.Storage)
	// The token ledger may have acquired resources even on startup failure.
	if s != nil {
		env.OnStop(s.Close)
	}
	if err != nil {
		return Outputs{}, err
	}
	return Outputs{Service: s, CheckMembership: s.Auth.CheckMembership}, nil
}
