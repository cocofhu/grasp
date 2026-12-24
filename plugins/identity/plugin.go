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
	config "github.com/cocofhu/grasp/plugins/identity/settings"
	"github.com/cocofhu/grasp/plugins/identity/share"
	shareapi "github.com/cocofhu/grasp/plugins/identity/share/api"
	ledgerapi "github.com/cocofhu/grasp/plugins/identity/usage/api"
	"github.com/cocofhu/grasp/plugins/storage/objectstore"
)

type Inputs struct {
	Context       context.Context
	CurrentConfig func() *config.Config
	UsageBucket   objectstore.Bucket `cap:"storage.usage"`
	Storage       Storage            `cap:"storage"`
}

type Outputs struct {
	Auth            identityapi.Auth
	Settings        installationapi.Settings
	Capacity        installationapi.CapacityPolicy
	BindSandbox     func(installationapi.SandboxTuner) `cap:"identity.sandbox-limits"`
	Usage           ledgerapi.Writer
	Installation    installationapi.Service
	Embedding       shareapi.Embedding
	Audit           auditapi.Service                    `cap:"identity.audit"`
	Service         *Service                            `cap:"identity"`
	CheckMembership func(context.Context, string) error `cap:"identity.membership"`
}

func Register(env registry.Env, in Inputs) (Outputs, error) {
	s, err := New(in.Context, in.CurrentConfig, in.UsageBucket, in.Storage)
	// The token ledger may have acquired resources even on startup failure.
	if s != nil {
		env.OnStop(s.Close)
	}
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
		BindSandbox: s.Settings.Bind, Usage: s.Usage.Writer(),
		Installation: s.Installation, Embedding: share.EmbeddingFor(in.Storage.Database()),
	}, nil
}
