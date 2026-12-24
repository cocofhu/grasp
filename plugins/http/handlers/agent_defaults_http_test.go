package handlers_test

import (
	"encoding/json"
	"testing"

	"github.com/cocofhu/grasp/plugins/agent/lifecycle/lifecycletest"
	modelcatalog "github.com/cocofhu/grasp/plugins/agent/modelconfig/api/catalog"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
)

func TestAgentHTTPHasNoGitAuthorization(t *testing.T) {
	h := newHarness(t)
	selection := map[string]any{"items": []any{map[string]any{"credentialId": "gh"}}}
	w := h.do("POST", "/api/agents", map[string]any{"name": "git-http", "acpBackend": "cursor", "gitBindings": selection, "inheritGit": false})
	if w.Code != 201 {
		t.Fatalf("create = %d %s", w.Code, w.Body.String())
	}
	var got map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"gitBindings", "inheritGit", "repoIds"} {
		if _, exists := got[key]; exists {
			t.Fatalf("Agent response still exposes %s", key)
		}
	}
}

func TestSharedWorkspaceCannotOverrideAgentModel(t *testing.T) {
	h := newHarness(t)
	setSecretsKey(t)
	seedOnboardingModel(t, h)
	resolve := func(binding *modelrouting.AgentBinding) (string, error) {
		cfg, err := modelcatalog.NewConfigurations(h.db).Get(binding.ConfigurationID)
		if err != nil {
			return "", err
		}
		_, err = lifecycletest.NewConnections(h.db).ResolveConfiguration(string(cfg.Backend), *binding)
		return string(cfg.Backend), err
	}
	h.agents.SetModelConfigurationResolver(resolve)
	h.agents.SetSharedAgent(h.sharedAgent)
	w := h.do("PUT", "/api/installation/shared-agent-config", map[string]any{"env": map[string]string{"FEATURE": "keep", "ACP_BRIDGE_MODEL": "ignored"}})
	if w.Code != 200 {
		t.Fatalf("put = %d %s", w.Code, w.Body.String())
	}
	w = h.do("GET", "/api/installation/shared-agent-config", nil)
	if w.Code != 200 {
		t.Fatalf("get = %d", w.Code)
	}
	var got map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"repoIds", "aiCredentialId", "openCodeCredentialId", "gitBindings", "modelBinding", "acpBackend"} {
		if _, exists := got[key]; exists {
			t.Fatalf("shared config still exposed %s", key)
		}
	}
	env := got["env"].(map[string]any)
	if env["FEATURE"] != "keep" || env["ACP_BRIDGE_MODEL"] != nil {
		t.Fatal("shared config did not restrict environment to non-model settings")
	}
	w = h.do("PUT", "/api/installation/shared-agent-config", map[string]any{"acpBackend": "codex", "modelBinding": map[string]any{"kind": "configuration", "configurationId": "model-onboarding"}})
	if w.Code != 200 {
		t.Fatalf("save defaults = %d %s", w.Code, w.Body.String())
	}
	var saved map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &saved); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"acpBackend", "modelBinding"} {
		if _, ok := saved[key]; ok {
			t.Fatalf("shared config returned %s", key)
		}
	}
	w = h.do("POST", "/api/agents", map[string]any{"name": "local", "inheritModel": true, "modelBinding": map[string]any{"kind": "configuration", "configurationId": "model-onboarding"}})
	if w.Code != 201 {
		t.Fatalf("save explicit model: %d %s", w.Code, w.Body.String())
	}
	checkOnboardingReference(t, w.Body.Bytes())
	var gotAgent map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &gotAgent); err != nil {
		t.Fatal(err)
	}
	if _, ok := gotAgent["inheritModel"]; ok || gotAgent["acpBackend"] != "cursor" {
		t.Fatalf("unexpected Agent response: %s", w.Body.String())
	}
	checkRejectedBindingOverrides(t, h)
	if w = h.do("PUT", "/api/agents/local", map[string]any{"acpBackend": "cursor"}); w.Code != 200 {
		t.Fatalf("save draft: %d %s", w.Code, w.Body.String())
	}
	agent, ok := h.agents.Get("local")
	if !ok || agent.ModelBinding != nil || h.agents.Effective(agent).ModelBinding != nil {
		t.Fatal("draft unexpectedly acquired a model")
	}
}

func checkOnboardingReference(t *testing.T, body []byte) {
	t.Helper()
	var obj struct {
		Binding map[string]any `json:"modelBinding"`
	}
	if err := json.Unmarshal(body, &obj); err != nil || len(obj.Binding) != 2 || obj.Binding["kind"] != "configuration" || obj.Binding["configurationId"] != "model-onboarding" {
		t.Fatalf("unexpected model reference %s", body)
	}
}

func checkRejectedBindingOverrides(t *testing.T, h *harness) {
	t.Helper()
	const path = "/api/agents/local"
	for field, value := range map[string]any{"credentialId": "", "connectionId": "other", "modelId": "override", "auxiliaryModelIds": []string{"extra"}, "toolSettings": map[string]any{}} {
		w := h.do("PUT", path, map[string]any{"modelBinding": map[string]any{
			"kind": "configuration", "configurationId": "model-onboarding", field: value,
		}})
		if w.Code != 400 {
			t.Fatalf("%s accepted field %s, status %d", path, field, w.Code)
		}
	}
	checkOnboardingReference(t, h.do("GET", path, nil).Body.Bytes())
}
