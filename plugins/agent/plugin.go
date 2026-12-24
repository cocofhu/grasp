package agent

import (
	"context"

	"github.com/cocofhu/grasp/kernel/registry"
	agentcatalog "github.com/cocofhu/grasp/plugins/agent/catalog"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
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
	env.OnStop(s.Catalog.Close)
	github := credential.NewGitHubDeviceFlow(s.Credentials, in.Config.GitHubOAuthClientID)
	s.Credentials.SetGitHubLoginLookup(github.LookupLogin)
	return Outputs{
		Service: s, Credentials: s.Credentials, Catalog: s.Catalog, Shared: s.Shared,
		GitHubDevice: github, CodexDevice: credential.NewCodexDeviceFlow(s.Credentials, in.Config.CodexAuthBaseURL),
		ModelConnections: s.Models.Connections, ModelConfigurations: s.Models.Configurations,
		Onboarding: s.Onboarding, OpenCode: s.OpenCode,
	}, nil
}
