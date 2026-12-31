package handlers_test

import (
	"encoding/json"
	"testing"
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

func TestAgentModelBindingIsExplicit(t *testing.T) {
	h := newOnboardingHTTPHarness(t)
	setSecretsKey(t)
	seedOnboardingModel(t, h)
	w := h.do("POST", "/api/agents", map[string]any{"name": "local", "inheritModel": true, "modelBinding": map[string]any{"kind": "configuration", "configurationId": "model-onboarding"}})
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
	if !ok || agent.ModelBinding != nil {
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
