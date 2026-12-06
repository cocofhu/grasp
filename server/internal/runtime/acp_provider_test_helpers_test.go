package runtime

import (
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/cocofhu/grasp/internal/models"
)

const testInstallationID = "fixture-installation"

// withTestProviderDefaults supplies the installation and model fixtures.
func withTestProviderDefaults(opts Options) Options {
	if opts.InstallationID == "" {
		opts.InstallationID = testInstallationID
	}
	if opts.ModelBinding == nil {
		opts.ModelBinding = testModelBinding
	}
	return opts
}

// newACPProvider builds a Cursor-backend ACP provider for tests.
// Production wiring uses NewProviderRegistry → newBaseACPProvider.
func newACPProvider(host *mcp.Host, opts Options) ExecProvider {
	return newBaseACPProvider(host, withTestProviderDefaults(opts), models.AcpBackendCursor)
}

// testModelBinding supplies an explicit saved model fixture for each test CLI.
func testModelBinding(backend string, binding *modelrouting.Binding) (modelrouting.Resolved, error) {
	if err := modelrouting.ValidateConfigurationReference(binding); err != nil {
		return modelrouting.Resolved{}, err
	}
	resolved := modelrouting.Resolved{Backend: modelrouting.Backend(backend), CredentialID: "test-model-key", Secret: "fake", Binding: modelrouting.Binding{Kind: "platform", CredentialID: "test-model-key", ModelID: "auto"}}
	switch backend {
	case "codex":
		resolved.Secret = chatgptLogin
	case "opencode", "deepseek_harness":
		resolved.Binding = modelrouting.Binding{Kind: "connection", ConnectionID: "test-connection", ModelID: "test/model"}
		resolved.Connection = &modelrouting.Connection{ID: "test-connection", Protocol: modelrouting.ProtocolChat, ProviderID: "test", BaseURL: "https://test.example/v1", Auth: modelrouting.Auth{Scheme: "bearer"}, Models: []modelrouting.Model{{ID: "test/model"}}}
	}
	return resolved, nil
}
