package sandboxtest

import (
	"errors"
	"testing"
	"time"

	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
)

func WaitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	WaitForWithin(t, what, 8*time.Second, cond)
}

// WaitForWithin allows a larger budget for fixtures that stream thousands of events.
func WaitForWithin(t *testing.T, what string, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func FixtureModelBinding() *modelrouting.AgentBinding {
	return &modelrouting.AgentBinding{Kind: modelrouting.BindingConfiguration, ConfigurationID: "sandbox-fixture"}
}

func ResolveFixtureModel(backend string, binding *modelrouting.AgentBinding) (modelrouting.Resolved, error) {
	if binding == nil || binding.Kind != modelrouting.BindingConfiguration || binding.ConfigurationID == "" {
		return modelrouting.Resolved{}, errors.New("model configuration is required")
	}
	resolved := modelrouting.Resolved{
		Backend: clicatalog.Backend(backend), CredentialID: "fixture-key", Secret: "test-key",
		Binding: modelrouting.Binding{Kind: modelrouting.BindingPlatform, ModelID: "fixture-model"},
	}
	var protocol string
	switch resolved.Backend {
	case clicatalog.BackendOpenCode:
		protocol = modelrouting.ProtocolChat
	case clicatalog.BackendCodex:
		protocol = modelrouting.ProtocolResponses
	case clicatalog.BackendDeepSeekHarness:
		protocol = modelrouting.ProtocolAnthropic
	default:
		return resolved, nil
	}
	resolved.Binding.Kind = modelrouting.BindingConnection
	resolved.Connection = &modelrouting.Connection{
		ID: "fixture-connection", ProviderID: "custom", Protocol: protocol, BaseURL: "https://models.example/v1",
		Auth:   modelrouting.Auth{Scheme: modelrouting.AuthBearer},
		Models: []modelrouting.Model{{ID: "fixture-model", Source: modelrouting.CatalogSourceManual}},
	}
	return resolved, nil
}

func FixtureRepositoryCredential(id string) (envauth.GitCredentialValue, bool) {
	const githubCredentialID, gitlabCredentialID = "gh", "gl"
	switch id {
	case githubCredentialID:
		return envauth.GitCredentialValue{EnvKey: "GITHUB_TOKEN", Secret: "selected-gh-token", Host: "https://github.com"}, true
	case gitlabCredentialID:
		return envauth.GitCredentialValue{EnvKey: "GITLAB_TOKEN", Secret: "selected-gl-token", Host: "https://gitlab.com"}, true
	default:
		return envauth.GitCredentialValue{}, false
	}
}
