package identity

import (
	"context"
	"time"

	"github.com/cocofhu/grasp/kernel/lifecycle"
	"github.com/cocofhu/grasp/kernel/registry"
	identityapi "github.com/cocofhu/grasp/plugins/identity/accounts/api"
	auditapi "github.com/cocofhu/grasp/plugins/identity/audit/api"
	installationapi "github.com/cocofhu/grasp/plugins/identity/installation/api"
	"github.com/cocofhu/grasp/plugins/identity/installation/api/capacity"
	"github.com/cocofhu/grasp/plugins/identity/installation/api/pricing"
	config "github.com/cocofhu/grasp/plugins/identity/settings"
	"github.com/cocofhu/grasp/plugins/identity/share"
	shareapi "github.com/cocofhu/grasp/plugins/identity/share/api"
)

type Inputs struct {
	Context       context.Context
	CurrentConfig func() *config.Config
	Storage       Storage `cap:"storage"`
}

type Outputs struct {
	Auth            identityapi.Auth
	Settings        installationapi.Settings
	Capacity        installationapi.CapacityPolicy
	BindSandbox     func(installationapi.SandboxTuner) `cap:"identity.sandbox-limits"`
	Installation    installationapi.Service
	Pricing         *pricing.Settings `cap:"identity.pricing"`
	Embedding       shareapi.Embedding
	Audit           auditapi.Service                    `cap:"identity.audit"`
	Service         *Service                            `cap:"identity"`
	CheckMembership func(context.Context, string) error `cap:"identity.membership"`
}

func Register(env registry.Env, in Inputs) (Outputs, error) {
	s, err := New(in.Context, in.CurrentConfig, in.Storage)
	if err != nil {
		return Outputs{}, err
	}
	env.OnStart(func(ctx context.Context) (lifecycle.Stop, error) {
		watch, cancel := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() {
			defer close(done)
			s.Settings.WatchSandboxLimits(watch, 5*time.Second)
		}()
		return func(context.Context) error { cancel(); <-done; return nil }, nil
	})
	return Outputs{
		Service: s, Audit: s.Audit, CheckMembership: s.Auth.CheckMembership,
		Auth: s.Auth.Ports, Settings: s.Settings, Capacity: capacity.NewLock(in.Storage.Database()),
		BindSandbox:  s.Settings.Bind,
		Pricing:      pricing.New(in.Storage.Database()),
		Installation: s.Installation, Embedding: share.EmbeddingFor(in.Storage.Database()),
	}, nil
}
