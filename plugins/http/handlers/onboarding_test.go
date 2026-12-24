package handlers_test

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	credentialapi "github.com/cocofhu/grasp/plugins/agent/credentials/api"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/crypto"
	"github.com/cocofhu/grasp/plugins/agent/lifecycle/lifecycletest"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/modelconfigtest"
	"github.com/cocofhu/grasp/plugins/agent/onboarding"
	onboardingapi "github.com/cocofhu/grasp/plugins/agent/onboarding/api"
)

func setSecretsKey(t *testing.T) {
	t.Helper()
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	t.Setenv(crypto.SecretsKeyEnv, base64.StdEncoding.EncodeToString(b))
}

func TestBootstrapOnboardingAPI(t *testing.T) {
	setSecretsKey(t)
	hn := newHarness(t)
	seedOnboardingModel(t, hn)

	w := hn.do("POST", "/api/installation/bootstrap-onboarding", map[string]any{
		"modelConfigurationId": "",
	})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("no key: %d %s", w.Code, w.Body.String())
	}

	w = hn.seedInstallation(map[string]any{"name": "BootProj"})
	if w.Code != http.StatusOK {
		t.Fatalf("configure workspace: %d %s", w.Code, w.Body.String())
	}

	for _, req := range []map[string]any{
		{"modelConfigurationId": "model-onboarding"},
		{"modelConfigurationId": "model-onboarding", "agents": []map[string]any{{"templateId": "implement"}}},
	} {
		w = hn.do("POST", "/api/installation/bootstrap-onboarding", req)
		if w.Code != http.StatusOK {
			t.Fatalf("bootstrap: %d %s", w.Code, w.Body.String())
		}
		var res onboardingapi.OnboardingBootstrapResult
		if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
			t.Fatal(err)
		}
		if roster, listErr := hn.agents.List(); listErr != nil || res.DefaultAgentID != onboarding.DefaultAgentName || len(roster) != 1 || strings.Contains(w.Body.String(), "agentIds") {
			t.Fatalf("expected Assistant alone, got %s", w.Body.String())
		}
	}
	repositories, err := hn.onboardingRepositories.List()
	if err != nil || len(repositories) != 0 {
		t.Fatalf("unexpected repository provisioning: %+v %v", repositories, err)
	}
	name := onboarding.DefaultAgentName
	agent, ok, lookupErr := hn.h.Agents.Lookup(name)
	if lookupErr != nil {
		t.Fatal(lookupErr)
	}
	if !ok || agent.Env["GITHUB_TOKEN"] != "" || len(agent.CredentialBindings) != 0 {
		t.Fatalf("unexpected Git authorization for Agent %s", name)
	}
}

func seedOnboardingModel(t *testing.T, hn *harness) {
	t.Helper()
	credential, err := hn.onboardingCredentials.Create(credentialapi.CredentialInput{Purpose: "tool_auth", ToolID: "cursor", Name: "Cursor onboarding", Value: "test-key"})
	if err != nil {
		t.Fatal(err)
	}
	row := modelconfigtest.Configuration(modelrouting.Configuration{ID: "model-onboarding", Name: "Cursor model", Backend: "cursor", State: "active", Revision: 1, Binding: modelrouting.Binding{Kind: "platform", CredentialID: credential.ID, ModelID: "composer-2.5"}})
	if err := hn.db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	hn.agents.SetModelBindingResolver(func(backend string, binding *modelrouting.AgentBinding) error {
		_, err := lifecycletest.NewConnections(hn.db).ResolveConfiguration(backend, *binding)
		return err
	})
}
