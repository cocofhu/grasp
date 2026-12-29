package agent

import (
	"context"
	"errors"
	"os"

	"github.com/cocofhu/grasp/kernel/registry"
	agentcatalog "github.com/cocofhu/grasp/plugins/agent/catalog"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/codexlogin"
	credential "github.com/cocofhu/grasp/plugins/agent/credentials"
	deviceapi "github.com/cocofhu/grasp/plugins/agent/credentials/api/device"
	modelconfigapi "github.com/cocofhu/grasp/plugins/agent/modelconfig/api"
	onboardingapi "github.com/cocofhu/grasp/plugins/agent/onboarding/api"
	"github.com/cocofhu/grasp/plugins/agent/opencodecatalog"
	config "github.com/cocofhu/grasp/plugins/agent/settings"
)

type Inputs struct {
	Context context.Context
	Config  config.Config
	Storage Storage `cap:"storage"`
}

type Outputs struct {
	GitHubDevice        deviceapi.GitHubDeviceFlow
	CodexDevice         deviceapi.CodexDeviceFlow
	Logins              *codexlogin.Module `cap:"agent.codex-logins"`
	Shared              agentapi.SharedSettings
	ModelConnections    modelconfigapi.Connections
	ModelConfigurations modelconfigapi.Configurations
	Onboarding          onboardingapi.Onboarding
	OpenCode            *opencodecatalog.Store
	Service             *Service              `cap:"agent"`
	Credentials         *credential.Service   `cap:"agent.credentials"`
	Catalog             *agentcatalog.Service `cap:"agent.catalog"`
}

func Register(env registry.Env, in Inputs) (Outputs, error) {
	s, err := New(in.Context, in.Config, in.Storage)
	if err != nil {
		return Outputs{}, err
	}
	cfg := in.Config.CodexLogin
	logins := codexlogin.New(s.Credentials, cfg)
	closeDeviceRedis, err := s.Credentials.ConnectDeviceRedis(in.Context, os.Getenv("GRASP_REDIS_URL"))
	env.OnStop(func(ctx context.Context) error {
		logins.Stop()
		if closeDeviceRedis != nil {
			return errors.Join(closeDeviceRedis(ctx), s.Catalog.Close(ctx))
		}
		return s.Catalog.Close(ctx)
	})
	if err != nil {
		return Outputs{}, err
	}
	github := credential.NewGitHubDeviceFlow(s.Credentials, in.Config.GitHubOAuthClientID, "https://github.com", "https://api.github.com")
	s.Credentials.SetGitHubLoginLookup(github.LookupLogin)
	return Outputs{
		Service: s, Credentials: s.Credentials, Catalog: s.Catalog, Shared: s.Shared,
		GitHubDevice: github, CodexDevice: credential.NewCodexDeviceFlow(s.Credentials, cfg.CodexAuthBaseURL()),
		Logins:           logins,
		ModelConnections: s.Models.Connections, ModelConfigurations: s.Models.Configurations,
		Onboarding: s.Onboarding, OpenCode: s.OpenCode,
	}, nil
}

type Bindings struct {
	Notifier codexlogin.LoginNotifier `cap:"sandbox.codex-notifier"`
}

// Connect installs login hooks for the server. Polling starts only after the
// project has reconciled its running instances.
func (o Outputs) Connect(in Bindings) error {
	return o.Logins.Connect(in.Notifier)
}
