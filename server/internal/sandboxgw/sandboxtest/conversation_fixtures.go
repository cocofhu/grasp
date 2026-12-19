package sandboxtest

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/clicatalog"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/internal/runtime"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

func WaitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func AssertConversationEnglishClient(t *testing.T, client *sandbox.ACPClient) {
	t.Helper()
	res, _ := client.ReplayTurn([]json.RawMessage{json.RawMessage(`{"op":"event","data":{"type":"prompt_done","stopReason":"stuck"}}`)})
	if want := prompts.Text(lang.EN, prompts.TurnAgentIdle, nil); res.ErrorText != want {
		t.Fatalf("Conversation turn error = %q, want %q", res.ErrorText, want)
	}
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

func FixtureRepositoryCredential(id string) (runtime.GitCredentialValue, bool) {
	const githubCredentialID, gitlabCredentialID = "gh", "gl"
	switch id {
	case githubCredentialID:
		return runtime.GitCredentialValue{EnvKey: "GITHUB_TOKEN", Secret: "selected-gh-token", Host: "https://github.com"}, true
	case gitlabCredentialID:
		return runtime.GitCredentialValue{EnvKey: "GITLAB_TOKEN", Secret: "selected-gl-token", Host: "https://gitlab.com"}, true
	default:
		return runtime.GitCredentialValue{}, false
	}
}
