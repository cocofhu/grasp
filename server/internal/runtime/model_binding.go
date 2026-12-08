package runtime

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/cocofhu/grasp/internal/envauth"
	"github.com/cocofhu/grasp/internal/modelrouting"
)

type sandboxModelConnection struct {
	ConnectionID      string                    `json:"connectionId"`
	ProviderID        string                    `json:"providerId"`
	Protocol          string                    `json:"protocol"`
	BaseURL           string                    `json:"baseUrl"`
	Auth              modelrouting.Auth         `json:"auth"`
	Models            []modelrouting.Model      `json:"models"`
	SelectedModelID   string                    `json:"selectedModelId"`
	ToolSettings      modelrouting.ToolSettings `json:"toolSettings,omitempty"`
	ModelServiceTiers map[string][]string       `json:"modelServiceTiers,omitempty"`
}

type sandboxConfiguredModel struct {
	ID                string   `json:"id"`
	Vendor            string   `json:"vendor,omitempty"`
	ReasoningEfforts  []string `json:"reasoningEfforts,omitempty"`
	ReasoningDisabled bool     `json:"reasoningDisabled,omitempty"`
	ServiceTiers      []string `json:"serviceTiers,omitempty"`
}

const (
	EnvACPBridgeModel    = envauth.EnvACPBridgeModel
	EnvModelConnection   = "GRASP_MODEL_CONNECTION"
	EnvModelAPIKey       = "GRASP_MODEL_API_KEY"
	EnvModelCredentialID = "GRASP_MODEL_CREDENTIAL_ID"
	// EnvModelConfigurationID freezes the selected group alongside the launch
	// environment, so parked workflow sessions retain their original identity.
	EnvModelConfigurationID = "GRASP_MODEL_CONFIGURATION_ID"
	// EnvConfiguredModels is the ordered allow-list for interactive switching.
	// Index 0 is the primary model and may be empty when the tool should choose.
	EnvConfiguredModels = "GRASP_CONFIGURED_MODELS"
	// EnvInitialChatModel pins only the first sandbox chat. Empty follows the primary.
	EnvInitialChatModel = "GRASP_INITIAL_CHAT_MODEL"
)

// ModelBindingResolver resolves only selected, active references. The secret is
// never persisted in an Agent, connection DTO, run snapshot or config document.
type ModelBindingResolver func(string, *modelrouting.Binding) (modelrouting.Resolved, error)

// ApplyModelBinding replaces every legacy coding-provider selection as a unit.
// Git/SSH credentials remain independent. A missing or revoked reference fails
// before a sandbox is created instead of falling back to a workspace secret.
func ApplyModelBinding(env map[string]string, backend string, binding *modelrouting.Binding, resolve ModelBindingResolver) error {
	if err := modelrouting.ValidateConfigurationReference(binding); err != nil {
		return err
	}
	if resolve == nil {
		return fmt.Errorf("model binding resolver unavailable")
	}
	resolved, err := resolve(backend, binding)
	if err != nil {
		return err
	}
	if strings.TrimSpace(resolved.Secret) == "" {
		return fmt.Errorf("selected model credential is unavailable")
	}
	ClearModelRoutingEnv(env)
	if binding != nil && binding.Kind == modelrouting.BindingConfiguration {
		env[EnvModelConfigurationID] = binding.ConfigurationID
	}
	env[EnvModelCredentialID] = resolved.CredentialID
	switch resolved.Binding.Kind {
	case modelrouting.BindingPlatform:
		key := CredentialEnvKeyForBackend(backend)
		if key == "" {
			return fmt.Errorf("%s has no platform credential mode", backend)
		}
		env[key] = resolved.Secret
		env[EnvACPBridgeModel] = resolved.Binding.ModelID
		if backend == string(modelrouting.BackendOpenCode) {
			env["GRASP_OPENCODE_PROVIDER"] = "opencode"
		}
		applyConfigurationSite(env, backend, resolved.Binding.ToolSettings.Site)
	case modelrouting.BindingConnection:
		if resolved.Connection == nil {
			return fmt.Errorf("selected model connection is unavailable")
		}
		c := resolved.Connection
		var modelServiceTiers map[string][]string
		if strings.TrimSpace(backend) == string(modelrouting.BackendCodex) {
			modelServiceTiers = modelrouting.ConnectionModelServiceTiers(*c)
		}
		config := sandboxModelConnection{
			ConnectionID: c.ID, ProviderID: c.ProviderID, Protocol: c.Protocol, BaseURL: c.BaseURL, Auth: c.Auth,
			Models: c.Models, SelectedModelID: resolved.Binding.ModelID, ToolSettings: resolved.Binding.ToolSettings,
			ModelServiceTiers: modelServiceTiers,
		}
		data, err := json.Marshal(config)
		if err != nil {
			return fmt.Errorf("encode model connection: %w", err)
		}
		env[EnvModelConnection] = string(data)
		env[EnvModelAPIKey] = resolved.Secret
		env[EnvACPBridgeModel] = resolved.Binding.ModelID
	default:
		return fmt.Errorf("model binding did not resolve to a concrete source")
	}
	// Automation reads only the primary model. An empty primary stays empty
	// even when auxiliary models exist; the allow-list is a separate env value.
	configured, err := configuredModelsJSON(resolved)
	if err != nil {
		return err
	}
	env[EnvConfiguredModels] = configured
	delete(env, EnvACPBridgeReasoningEffort)
	if effort := primaryOpenCodeEffort(backend, resolved); effort != "" {
		env[EnvACPBridgeReasoningEffort] = effort
	}
	return nil
}

// applyConfigurationSite makes a model group's site win over the Agent's site
// alias. Official vars (CODEBUDDY_INTERNET_ENVIRONMENT, TRAECLI_HOST) here are
// manual Agent overrides, e.g. an enterprise Trae domain, and still win.
func applyConfigurationSite(env map[string]string, backend, site string) {
	if site == "" {
		return
	}
	switch NormalizeBackend(backend) {
	case modelrouting.BackendCodeBuddy:
		// Staging runs on the public site; a manual staging Agent keeps it.
		if site == string(codeBuddyRegionPublic) && strings.EqualFold(strings.TrimSpace(env[EnvCodeBuddyRegion]), string(codeBuddyRegionStaging)) {
			return
		}
		env[EnvCodeBuddyRegion] = site
	case modelrouting.BackendTrae:
		env[EnvTraeRegion] = site
	case modelrouting.BackendKimiCode:
		env[EnvKimiCodeRegion] = site
	case modelrouting.BackendUnset, modelrouting.BackendCursor, modelrouting.BackendClaudeCode,
		modelrouting.BackendOpenCode, modelrouting.BackendCodex, modelrouting.BackendDeepSeekHarness:
		// These tools have no configuration site override.
	}
}

func primaryOpenCodeEffort(backend string, resolved modelrouting.Resolved) string {
	if backend != string(modelrouting.BackendOpenCode) {
		return ""
	}
	id := strings.TrimSpace(resolved.Binding.ModelID)
	effort := strings.TrimSpace(resolved.Binding.ToolSettings.ModelEfforts[id])
	if !modelrouting.ValidEffortToken(effort) {
		return ""
	}
	return effort
}

func configuredModelsJSON(resolved modelrouting.Resolved) (string, error) {
	vendor := string(resolved.Backend)
	if resolved.Connection != nil && strings.TrimSpace(resolved.Connection.ProviderID) != "" {
		vendor = resolved.Connection.ProviderID
	}
	modelItem := func(id string) sandboxConfiguredModel {
		id = strings.TrimSpace(id)
		efforts := modelrouting.ReasoningEfforts(string(resolved.Backend), id, resolved.Connection)
		if resolved.Backend == modelrouting.BackendOpenCode {
			efforts = modelrouting.SessionEffortChoices(efforts, resolved.Binding.ToolSettings.ModelEfforts[id])
		}
		value := sandboxConfiguredModel{ID: id, Vendor: vendor, ReasoningEfforts: efforts, ServiceTiers: modelrouting.ServiceTiers(string(resolved.Backend), id, resolved.Connection)}
		if resolved.Connection != nil && !modelrouting.FixedEffortBinding(string(resolved.Backend), resolved.Connection) {
			for _, model := range resolved.Connection.Models {
				if model.ID == id && model.Capabilities.Reasoning != nil && !*model.Capabilities.Reasoning {
					value.ReasoningDisabled = true
				}
			}
		}
		return value
	}
	items := []sandboxConfiguredModel{modelItem(resolved.Binding.ModelID)}
	for _, id := range resolved.Binding.AuxiliaryModelIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		items = append(items, modelItem(id))
	}
	data, err := json.Marshal(items)
	if err != nil {
		return "", fmt.Errorf("encode configured models: %w", err)
	}
	return string(data), nil
}

// ClearModelRoutingEnv removes only coding authentication and derived model
// routing. It deliberately leaves repository, SSH, MCP and run coordinates.
func ClearModelRoutingEnv(env map[string]string) {
	for _, key := range ModelRoutingEnvKeys() {
		delete(env, key)
	}
}

// ModelRoutingEnvKeys lists tool authentication and model-derived variables.
// Re-prime callers also clear these after a platform restart, when no previous
// in-memory Spec remains to enumerate the old tool's injected credentials.
func ModelRoutingEnvKeys() []string {
	return []string{
		envauth.EnvCursorAPIKey, envauth.EnvClaudeAPIKey, envauth.EnvCodeBuddyAPIKey,
		envauth.EnvTraeAPIKey, envauth.EnvOpenCodeAPIKey, envauth.EnvCodexAuthFile, envauth.EnvDeepSeekAPIKey, envauth.EnvKimiCodeAPIKey,
		"CURSOR_API_KEY", "ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "CODEBUDDY_API_KEY",
		"TRAECLI_PERSONAL_ACCESS_TOKEN", "OPENCODE_API_KEY", "OPENAI_API_KEY", "CODEX_API_KEY", "DEEPSEEK_API_KEY",
		"ACP_CURSOR_API_KEY", "ACP_CLAUDE_API_KEY", "ACP_CODEBUDDY_API_KEY", "ACP_CODEX_API_KEY", "ACP_DEEPSEEK_API_KEY", "ACP_DEEPSEEK_HARNESS_API_KEY",
		"KIMI_CODE_API_KEY", "ACP_KIMI_CODE_API_KEY",
		EnvModelConnection, EnvModelAPIKey, EnvModelCredentialID, EnvModelConfigurationID, EnvACPBridgeModel, EnvConfiguredModels, EnvInitialChatModel, EnvACPBridgeServiceTier, "GRASP_OPENCODE_PROVIDER", "GRASP_OPENCODE_BASE_URL", "GRASP_OPENCODE_MODEL_VISION",
		"ANTHROPIC_BASE_URL", "ANTHROPIC_MODEL", "ANTHROPIC_SMALL_FAST_MODEL", "CLAUDE_CODE_SUBAGENT_MODEL",
		"ANTHROPIC_DEFAULT_MODEL", "ANTHROPIC_DEFAULT_OPUS_MODEL", "ANTHROPIC_DEFAULT_FABLE_MODEL", "ANTHROPIC_DEFAULT_SONNET_MODEL", "ANTHROPIC_DEFAULT_HAIKU_MODEL",
		"CLAUDE_CODE_SUBAGENT_MODEL_FORCE", "CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX", "CLAUDE_CODE_USE_FOUNDRY", "CLAUDE_CODE_USE_CCR",
		"OPENAI_BASE_URL", "CODEBUDDY_BASE_URL", "CODEBUDDY_MODEL", "CODEBUDDY_SMALL_FAST_MODEL", "CODEBUDDY_BIG_SLOW_MODEL", "CODEBUDDY_CODE_SUBAGENT_MODEL", "CODEBUDDY_SUBAGENT_MODEL",
	}
}

// PrepareBoundAuth keeps the existing platform login contract and delegates
// explicit model connections to the in-sandbox adapter, which supports their
// protocol-specific authentication without pretending they are platform keys.
func PrepareBoundAuth(backend modelrouting.Backend, env map[string]string, workDir string, sharedWorkDir ...string) (map[string]string, error) {
	if env[EnvModelConnection] != "" {
		if strings.TrimSpace(env[EnvModelAPIKey]) == "" {
			return nil, fmt.Errorf("model connection credential is unavailable")
		}
		return env, nil
	}
	return PrepareAuthEnv(backend, env, workDir, sharedWorkDir...)
}

// InstallBoundCodexLoginFile installs platform login material only when that
// source was selected. A Responses connection authenticates with its own key.
func InstallBoundCodexLoginFile(backend modelrouting.Backend, home, body string, env map[string]string) error {
	if env[EnvModelConnection] != "" {
		return nil
	}
	return InstallCodexLoginFile(backend, home, body)
}

// CodexLoginCredentialID is the workspace credential that supplied the Codex
// login, from the selected model configuration.
func CodexLoginCredentialID(env map[string]string) string {
	return strings.TrimSpace(env[EnvModelCredentialID])
}
