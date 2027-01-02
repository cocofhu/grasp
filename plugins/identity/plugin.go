package identity

import (
	"context"
	"os"

	"github.com/cocofhu/grasp/kernel/registry"
	accounts "github.com/cocofhu/grasp/plugins/identity/accounts"
	identityapi "github.com/cocofhu/grasp/plugins/identity/accounts/api"
	auditapi "github.com/cocofhu/grasp/plugins/identity/audit/api"
	installationapi "github.com/cocofhu/grasp/plugins/identity/installation/api"
	"github.com/cocofhu/grasp/plugins/identity/installation/api/capacity"
	"github.com/cocofhu/grasp/plugins/identity/installation/api/pricing"
	config "github.com/cocofhu/grasp/plugins/identity/settings"
)

type Inputs struct {
	Context       context.Context
	CurrentConfig func() *config.Config
	Storage       Storage `cap:"storage"`
}

type Outputs struct {
	Auth            identityapi.Auth
	GatewayKeys     identityapi.SSHGatewayKeys
	Settings        installationapi.Settings
	Capacity        installationapi.CapacityPolicy
	Installation    installationapi.Service
	Pricing         *pricing.Settings                   `cap:"identity.pricing"`
	Audit           auditapi.Service                    `cap:"identity.audit"`
	Service         *Service                            `cap:"identity"`
	CheckMembership func(context.Context, string) error `cap:"identity.membership"`
}

func Register(env registry.Env, in Inputs) (Outputs, error) {
	client, err := accounts.OpenRedis(in.Context, os.Getenv("GRASP_REDIS_URL"))
	if err != nil {
		return Outputs{}, err
	}
	env.OnStop(func(context.Context) error { return client.Close() })
	s := New(in.CurrentConfig, in.Storage, client)
	return Outputs{
		Service: s, GatewayKeys: s.SSHKeys, Audit: s.Audit, CheckMembership: s.Auth.CheckMembership,
		Auth: s.Auth.Ports, Settings: s.Settings, Capacity: capacity.NewLock(in.Storage.Database()),
		Pricing:      pricing.New(in.Storage.Database()),
		Installation: s.Installation,
	}, nil
}
