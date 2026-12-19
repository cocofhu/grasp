package handlers_test

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	modelcatalog "github.com/cocofhu/grasp/internal/modelconfig/api/catalog"

	credentialapi "github.com/cocofhu/grasp/internal/credential/api"
	"github.com/cocofhu/grasp/internal/crypto"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/internal/modelconfig/modelconfigtest"
	"github.com/cocofhu/grasp/internal/onboarding"

	onboardingapi "github.com/cocofhu/grasp/internal/onboarding/api"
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

	w = hn.do("POST", "/api/installation/bootstrap-onboarding", map[string]any{
		"modelConfigurationId": "model-onboarding",
		"agents":               []map[string]any{{"templateId": "implement"}},
	})
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "clarify") {
		t.Fatalf("team without clarify: %d %s", w.Code, w.Body.String())
	}

	w = hn.seedInstallation(map[string]any{"name": "BootProj"})
	if w.Code != http.StatusOK {
		t.Fatalf("configure workspace: %d %s", w.Code, w.Body.String())
	}

	w = hn.do("POST", "/api/installation/bootstrap-onboarding", map[string]any{
		"modelConfigurationId": "model-onboarding",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("non-default bootstrap: %d %s", w.Code, w.Body.String())
	}
	var otherRes onboardingapi.OnboardingBootstrapResult
	if err := json.Unmarshal(w.Body.Bytes(), &otherRes); err != nil {
		t.Fatal(err)
	}
	if len(otherRes.AgentIDs) != len(hn.agents.Builtins().CanonicalOnboardingNames(lang.ZH)) {
		t.Fatalf("non-default agents: %+v", otherRes)
	}
	for _, id := range otherRes.AgentIDs {
		if id == "" {
			t.Fatalf("non-default must derive names, got %q", id)
		}
	}

	w = hn.do("POST", "/api/installation/bootstrap-onboarding", map[string]any{
		"modelConfigurationId": "model-onboarding",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("bootstrap: %d %s", w.Code, w.Body.String())
	}
	var res onboardingapi.OnboardingBootstrapResult
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if len(res.AgentIDs) != len(hn.agents.Builtins().CanonicalOnboardingNames(lang.ZH)) || res.DefaultAgentID != onboarding.DefaultAgentName {
		t.Fatalf("bad result: %+v", res)
	}

	w = hn.do("POST", "/api/installation/bootstrap-onboarding", map[string]any{
		"modelConfigurationId": "model-onboarding",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("second: %d %s", w.Code, w.Body.String())
	}
	var res2 onboardingapi.OnboardingBootstrapResult
	_ = json.Unmarshal(w.Body.Bytes(), &res2)
	if res2.DefaultAgentID != res.DefaultAgentID || !slices.Equal(res.AgentIDs, res2.AgentIDs) {
		t.Fatal("bootstrap changed the saved team")
	}
	repositories, err := hn.onboardingRepositories.List()
	if err != nil || len(repositories) != 0 {
		t.Fatalf("unexpected repository provisioning: %+v %v", repositories, err)
	}
	for _, name := range append(res.AgentIDs, res.DefaultAgentID) {
		agent, ok := hn.h.Agents.Get(name)
		if !ok || agent.Env["GITHUB_TOKEN"] != "" || len(agent.CredentialBindings) != 0 {
			t.Fatalf("unexpected Git authorization for Agent %s", name)
		}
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
		_, err := modelcatalog.NewConnections(hn.db).ResolveConfiguration(backend, *binding)
		return err
	})
}
