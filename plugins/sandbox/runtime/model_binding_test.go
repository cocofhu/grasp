package runtime

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
)

func TestConfiguredModelsCarryExactEffortsWithoutExpandingModels(t *testing.T) {
	no := false
	connection := &modelrouting.Connection{ProviderID: "moonshot", Models: []modelrouting.Model{{ID: "kimi", ReasoningEfforts: []string{"quiet", "deep"}}, {ID: "fixed", Capabilities: modelrouting.ModelCapabilities{Reasoning: &no}}, {ID: "not-selected", ReasoningEfforts: []string{"ultra"}}}}
	binding := modelrouting.Binding{ModelID: "kimi", AuxiliaryModelIDs: []string{"fixed"}}
	raw, err := configuredModelsJSON(modelrouting.Resolved{Backend: "deepseek_harness", Binding: binding, Connection: connection})
	if err != nil {
		t.Fatal(err)
	}
	var items []struct {
		ID                string   `json:"id"`
		ReasoningEfforts  []string `json:"reasoningEfforts"`
		ReasoningDisabled bool     `json:"reasoningDisabled"`
	}
	if err := json.Unmarshal([]byte(raw), &items); err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].ID != "kimi" || strings.Join(items[0].ReasoningEfforts, ",") != "quiet,deep" || items[1].ID != "fixed" || len(items[1].ReasoningEfforts) != 0 || !items[1].ReasoningDisabled {
		t.Fatalf("wrong model capabilities: %s", raw)
	}
}

func TestApplyModelBindingKeepsSecretSeparateAndClearsPreviousSource(t *testing.T) {
	env := map[string]string{"ANTHROPIC_API_KEY": "old", "OPENAI_BASE_URL": "old", "GITHUB_TOKEN": "git", "MCP_URL": "mcp", "CODEBUDDY_BIG_SLOW_MODEL": "old-model", "CLAUDE_CODE_USE_VERTEX": "1", EnvACPBridgeServiceTier: "true"}
	binding := &modelrouting.AgentBinding{Kind: "configuration", ConfigurationID: "daily"}
	resolve := func(backend string, got *modelrouting.AgentBinding) (modelrouting.Resolved, error) {
		if backend != "codex" || got != binding {
			t.Fatal("incorrect binding resolution")
		}
		return modelrouting.Resolved{Binding: modelrouting.Binding{Kind: "connection", ConnectionID: "connection-a", ModelID: "vendor/raw/model"}, CredentialID: "key-a", Secret: "private-key-value", Connection: &modelrouting.Connection{
			ID: "connection-a", Protocol: modelrouting.ProtocolResponses, BaseURL: "https://models.example/v1", Auth: modelrouting.Auth{Scheme: "bearer"}, Models: []modelrouting.Model{{ID: "vendor/raw/model"}},
		}}, nil
	}
	if err := ApplyModelBinding(env, "codex", binding, resolve); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(env[EnvModelConnection], "private-key-value") || strings.Contains(env[EnvModelConnection], "key-a") {
		t.Fatal("credential leaked into connection metadata")
	}
	if env[EnvModelAPIKey] != "private-key-value" || env[EnvACPBridgeModel] != "vendor/raw/model" {
		t.Fatal("selected secret or raw model was lost")
	}
	if env["ANTHROPIC_API_KEY"] != "" || env["OPENAI_BASE_URL"] != "" || env["CODEBUDDY_BIG_SLOW_MODEL"] != "" || env["CLAUDE_CODE_USE_VERTEX"] != "" || env[EnvACPBridgeServiceTier] != "" || env["GITHUB_TOKEN"] != "git" || env["MCP_URL"] != "mcp" {
		t.Fatalf("incorrect environment isolation: %v", env)
	}
	if _, err := PrepareBoundAuth(clicatalog.BackendCodex, env, ""); err != nil {
		t.Fatalf("connection mode required a platform login: %v", err)
	}
	if id := CodexLoginCredentialID(env); id != "key-a" {
		t.Fatalf("credential owner = %s", id)
	}
}

func TestApplyModelBindingFailureDoesNotFallback(t *testing.T) {
	binding := &modelrouting.AgentBinding{Kind: "configuration", ConfigurationID: "revoked"}
	env := map[string]string{"OPENAI_API_KEY": "unrelated"}
	if err := ApplyModelBinding(env, "codex", binding, nil); err == nil {
		t.Fatal("missing resolver accepted")
	}
	if err := ApplyModelBinding(env, "codex", binding, func(string, *modelrouting.AgentBinding) (modelrouting.Resolved, error) {
		return modelrouting.Resolved{}, errors.New("credential revoked")
	}); err == nil {
		t.Fatal("revoked credential accepted")
	}
	if _, err := PrepareBoundAuth(clicatalog.BackendCodex, map[string]string{EnvModelConnection: "{}"}, ""); err == nil {
		t.Fatal("connection without a key accepted")
	}
}

func TestApplyOfficialToolBindingReplacesConnectionAndOtherToolCredentials(t *testing.T) {
	for _, tool := range []string{"opencode", "deepseek_harness"} {
		t.Run(tool, func(t *testing.T) {
			env := map[string]string{
				EnvModelConnection: "old-connection", EnvModelAPIKey: "old-generic-key",
				envauth.EnvOpenCodeAPIKey: "old-zen-key", envauth.EnvDeepSeekAPIKey: "old-deepseek-key",
				"OPENCODE_API_KEY": "old-zen-key", "DEEPSEEK_API_KEY": "old-deepseek-key",
				"GRASP_OPENCODE_PROVIDER": "third-party", "GRASP_OPENCODE_BASE_URL": "https://example.test/v1", "GITHUB_TOKEN": "git-test-key",
			}
			ref := &modelrouting.AgentBinding{Kind: "configuration", ConfigurationID: "official"}
			if err := ApplyModelBinding(env, tool, ref, func(string, *modelrouting.AgentBinding) (modelrouting.Resolved, error) {
				return modelrouting.Resolved{Backend: clicatalog.Backend(tool), CredentialID: "selected", Secret: "selected-test-key", Binding: modelrouting.Binding{Kind: "platform", CredentialID: "selected"}}, nil
			}); err != nil {
				t.Fatal(err)
			}
			key := CredentialEnvKeyForBackend(tool)
			if key == "" || env[key] != "selected-test-key" || env[EnvModelCredentialID] != "selected" || env[EnvModelConnection] != "" || env[EnvModelAPIKey] != "" || env["GRASP_OPENCODE_BASE_URL"] != "" || env["GITHUB_TOKEN"] != "git-test-key" {
				t.Fatal("official selection did not replace the previous model route")
			}
			prepared, err := PrepareBoundAuth(clicatalog.Backend(tool), env, "")
			if err != nil {
				t.Fatal(err)
			}
			if tool == "opencode" {
				if prepared["OPENCODE_API_KEY"] != "selected-test-key" || prepared["GRASP_OPENCODE_PROVIDER"] != "opencode" || prepared["DEEPSEEK_API_KEY"] != "" || prepared[envauth.EnvDeepSeekAPIKey] != "" {
					t.Fatal("Zen selection retained another provider")
				}
			} else if prepared["DEEPSEEK_API_KEY"] != "selected-test-key" || prepared["OPENCODE_API_KEY"] != "" || prepared["GRASP_OPENCODE_PROVIDER"] != "" || prepared[envauth.EnvOpenCodeAPIKey] != "" {
				t.Fatal("DeepSeek selection retained another provider")
			}
		})
	}
}

func TestApplyModelBindingUsesPrimaryAndListsAuxiliaryModels(t *testing.T) {
	env := map[string]string{EnvInitialChatModel: "forged", EnvConfiguredModels: "forged"}
	binding := &modelrouting.AgentBinding{Kind: "configuration", ConfigurationID: "daily"}
	resolve := func(string, *modelrouting.AgentBinding) (modelrouting.Resolved, error) {
		return modelrouting.Resolved{
			Backend: "cursor", CredentialID: "cursor-key", Secret: "cursor-secret",
			Binding: modelrouting.Binding{Kind: "platform", ModelID: "", AuxiliaryModelIDs: []string{"grok-4.7", "composer-2.5"}},
		}, nil
	}
	if err := ApplyModelBinding(env, "cursor", binding, resolve); err != nil {
		t.Fatal(err)
	}
	if env[EnvACPBridgeModel] != "" {
		t.Fatalf("empty primary fell back to an auxiliary model: %q", env[EnvACPBridgeModel])
	}
	if env[EnvInitialChatModel] != "" {
		t.Fatal("automation injected a chat selection")
	}
	if !strings.Contains(env[EnvConfiguredModels], `"id":""`) || !strings.Contains(env[EnvConfiguredModels], "grok-4.7") || !strings.Contains(env[EnvConfiguredModels], "composer-2.5") {
		t.Fatalf("allow-list: %s", env[EnvConfiguredModels])
	}
	if strings.Index(env[EnvConfiguredModels], "grok-4.7") > strings.Index(env[EnvConfiguredModels], "composer-2.5") {
		t.Fatal("auxiliary order was not preserved")
	}

	env = map[string]string{}
	resolve = func(string, *modelrouting.AgentBinding) (modelrouting.Resolved, error) {
		return modelrouting.Resolved{
			Backend: "opencode", CredentialID: "key", Secret: "secret",
			Binding:    modelrouting.Binding{Kind: "connection", ConnectionID: "c", ModelID: "primary", AuxiliaryModelIDs: []string{"aux"}},
			Connection: &modelrouting.Connection{ID: "c", ProviderID: "deepseek", Protocol: modelrouting.ProtocolChat, Models: []modelrouting.Model{{ID: "primary"}, {ID: "aux"}, {ID: "unused"}}},
		}, nil
	}
	if err := ApplyModelBinding(env, "opencode", binding, resolve); err != nil {
		t.Fatal(err)
	}
	if env[EnvACPBridgeModel] != "primary" || !strings.Contains(env[EnvModelConnection], `"selectedModelId":"primary"`) || strings.Contains(env[EnvModelConnection], `"selectedModelId":"aux"`) {
		t.Fatalf("connection automation used a non-primary model: ACP=%q connection=%s", env[EnvACPBridgeModel], env[EnvModelConnection])
	}
	if !strings.Contains(env[EnvConfiguredModels], "aux") || !strings.Contains(env[EnvConfiguredModels], "deepseek") {
		t.Fatalf("connection allow-list: %s", env[EnvConfiguredModels])
	}
}

func TestApplyModelBindingPlatformConfiguration(t *testing.T) {
	env := map[string]string{EnvModelAPIKey: "old", EnvModelConnection: "old", "CURSOR_API_KEY": "other"}
	binding := &modelrouting.AgentBinding{Kind: "configuration", ConfigurationID: "cursor-daily"}
	if err := ApplyModelBinding(env, "cursor", binding, func(string, *modelrouting.AgentBinding) (modelrouting.Resolved, error) {
		return modelrouting.Resolved{Binding: modelrouting.Binding{Kind: "platform", CredentialID: "cursor-key", ModelID: "auto"}, CredentialID: "cursor-key", Secret: "cursor-secret"}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if env[CredentialEnvKeyForBackend("cursor")] != "cursor-secret" || env[EnvModelAPIKey] != "" || env["CURSOR_API_KEY"] != "" {
		t.Fatal("previous source survived platform selection")
	}
	if err := ApplyModelBinding(env, "cursor", nil, nil); err == nil {
		t.Fatal("unconfigured Agent accepted")
	}
	if _, err := PrepareBoundAuth(clicatalog.BackendCodex, map[string]string{}, ""); !errors.Is(err, ErrCodexLoginFileMissing) {
		t.Fatalf("platform login gate was lost: %v", err)
	}
}

func TestApplyModelBindingConfigurationSiteOverridesAgentSite(t *testing.T) {
	cases := []struct {
		backend, site string
		env           map[string]string
		check         func(map[string]string) bool
	}{
		{"codebuddy", "ioa", map[string]string{EnvCodeBuddyRegion: "public"}, func(out map[string]string) bool {
			return out[EnvCodeBuddyRegion] == "ioa" && out[EnvCodeBuddyInternet] == "ioa"
		}},
		{"codebuddy", "ioa", map[string]string{EnvCodeBuddyRegion: "public", EnvCodeBuddyInternet: "staging-edge"}, func(out map[string]string) bool {
			return out[EnvCodeBuddyRegion] == "ioa" && out[EnvCodeBuddyInternet] == "staging-edge"
		}},
		{"codebuddy", "public", map[string]string{EnvCodeBuddyRegion: "staging"}, func(out map[string]string) bool {
			return out[EnvCodeBuddyRegion] == "staging" && out[EnvCodeBuddyInternet] == "public"
		}},
		{"codebuddy", "ioa", map[string]string{EnvCodeBuddyRegion: "staging"}, func(out map[string]string) bool {
			return out[EnvCodeBuddyRegion] == "ioa" && out[EnvCodeBuddyInternet] == "ioa"
		}},
		{"trae", "cn", map[string]string{EnvTraeRegion: "intl"}, func(out map[string]string) bool {
			return out[EnvTraeRegion] == "cn" && out[EnvTraeCLIHost] == ""
		}},
		{"trae", "intl", map[string]string{EnvTraeRegion: "cn"}, func(out map[string]string) bool {
			return out[EnvTraeRegion] == "intl" && out[EnvTraeCLIHost] == TraeIntlHost
		}},
		{"trae", "intl", map[string]string{EnvTraeCLIHost: "https://corp.example"}, func(out map[string]string) bool {
			return out[EnvTraeRegion] == "intl" && out[EnvTraeCLIHost] == "https://corp.example"
		}},
		{"kimi_code", "cn", map[string]string{EnvKimiCodeRegion: "intl"}, func(out map[string]string) bool { return out[EnvKimiCodeRegion] == "cn" }},
		{"codebuddy", "", map[string]string{EnvCodeBuddyRegion: "internal"}, func(out map[string]string) bool {
			return out[EnvCodeBuddyRegion] == "internal" && out[EnvCodeBuddyInternet] == "internal"
		}},
	}
	for _, tc := range cases {
		ref := &modelrouting.AgentBinding{Kind: "configuration", ConfigurationID: "group"}
		err := ApplyModelBinding(tc.env, tc.backend, ref, func(string, *modelrouting.AgentBinding) (modelrouting.Resolved, error) {
			return modelrouting.Resolved{Backend: clicatalog.Backend(tc.backend), CredentialID: "key", Secret: "secret", Binding: modelrouting.Binding{Kind: "platform", CredentialID: "key", ToolSettings: modelrouting.ToolSettings{Site: tc.site}}}, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		out, err := PrepareBoundAuth(clicatalog.Backend(tc.backend), tc.env, "")
		if err != nil || !tc.check(out) {
			t.Fatalf("%s site %q: %v %v", tc.backend, tc.site, out, err)
		}
	}
}

func TestOpenCodeSavedVariantIsTheRunDefault(t *testing.T) {
	env := map[string]string{EnvACPBridgeReasoningEffort: "stale"}
	binding := &modelrouting.AgentBinding{Kind: "configuration", ConfigurationID: "official"}
	resolve := func(string, *modelrouting.AgentBinding) (modelrouting.Resolved, error) {
		return modelrouting.Resolved{
			Backend: "opencode", CredentialID: "key", Secret: "secret",
			Binding: modelrouting.Binding{Kind: "platform", CredentialID: "key", ModelID: "opencode/gpt-5.5", ToolSettings: modelrouting.ToolSettings{ModelEfforts: map[string]string{"opencode/gpt-5.5": "high"}}},
		}, nil
	}
	if err := ApplyModelBinding(env, "opencode", binding, resolve); err != nil {
		t.Fatal(err)
	}
	if env[EnvACPBridgeReasoningEffort] != "high" || !strings.Contains(env[EnvConfiguredModels], `"high"`) || strings.Contains(env[EnvConfiguredModels], "ultra") {
		t.Fatalf("saved catalog variant was not advertised: effort=%q models=%s", env[EnvACPBridgeReasoningEffort], env[EnvConfiguredModels])
	}

	env = map[string]string{EnvACPBridgeReasoningEffort: "stale"}
	resolve = func(string, *modelrouting.AgentBinding) (modelrouting.Resolved, error) {
		return modelrouting.Resolved{
			Backend: "opencode", CredentialID: "key", Secret: "secret",
			Binding: modelrouting.Binding{Kind: "platform", CredentialID: "key", ModelID: "opencode/minimax-m3", ToolSettings: modelrouting.ToolSettings{ModelEfforts: map[string]string{"opencode/minimax-m3": "turbo"}}},
		}, nil
	}
	if err := ApplyModelBinding(env, "opencode", binding, resolve); err != nil {
		t.Fatal(err)
	}
	if env[EnvACPBridgeReasoningEffort] != "turbo" || strings.Contains(env[EnvConfiguredModels], "turbo") || strings.Contains(env[EnvConfiguredModels], "reasoningEfforts") {
		t.Fatalf("custom level stayed selectable: effort=%q models=%s", env[EnvACPBridgeReasoningEffort], env[EnvConfiguredModels])
	}

	env = map[string]string{EnvACPBridgeReasoningEffort: "stale"}
	resolve = func(string, *modelrouting.AgentBinding) (modelrouting.Resolved, error) {
		return modelrouting.Resolved{
			Backend: "opencode", CredentialID: "key", Secret: "secret",
			Binding: modelrouting.Binding{Kind: "platform", CredentialID: "key", ModelID: "opencode/kimi-k2.7-code"},
		}, nil
	}
	if err := ApplyModelBinding(env, "opencode", binding, resolve); err != nil {
		t.Fatal(err)
	}
	if env[EnvACPBridgeReasoningEffort] != "" || strings.Contains(env[EnvConfiguredModels], "reasoningEfforts") {
		t.Fatalf("a model without variants invented levels: effort=%q models=%s", env[EnvACPBridgeReasoningEffort], env[EnvConfiguredModels])
	}
}
