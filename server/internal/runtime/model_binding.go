package runtime

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/cocofhu/grasp/internal/clicatalog"
	"github.com/cocofhu/grasp/internal/envauth"
	"github.com/cocofhu/grasp/internal/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/internal/modelconfig/api/toolpolicy"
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
	EnvACPBridgeModel       = envauth.EnvACPBridgeModel
	EnvModelConnection      = envauth.EnvModelConnection
	EnvModelAPIKey          = envauth.EnvModelAPIKey
	EnvModelCredentialID    = envauth.EnvModelCredentialID
	EnvModelConfigurationID = envauth.EnvModelConfigurationID
	EnvConfiguredModels     = envauth.EnvConfiguredModels
	EnvInitialChatModel     = envauth.EnvInitialChatModel
)

// ModelBindingResolver resolves only selected, active references. The secret is
// never persisted in an Agent, connection DTO, run snapshot or config document.
type ModelBindingResolver func(string, *modelrouting.AgentBinding) (modelrouting.Resolved, error)

// ApplyModelBinding replaces the coding-provider selection as a unit.
// Git/SSH credentials remain independent. A missing or revoked reference fails
// before a sandbox is created instead of falling back to an installation credential.
func ApplyModelBinding(env map[string]string, backend string, binding *modelrouting.AgentBinding, resolve ModelBindingResolver) error {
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
		if backend == string(clicatalog.BackendOpenCode) {
			env["GRASP_OPENCODE_PROVIDER"] = "opencode"
		}
		applyConfigurationSite(env, backend, resolved.Binding.ToolSettings.Site)
	case modelrouting.BindingConnection:
		if resolved.Connection == nil {
			return fmt.Errorf("selected model connection is unavailable")
		}
		c := resolved.Connection
		var modelServiceTiers map[string][]string
		if strings.TrimSpace(backend) == string(clicatalog.BackendCodex) {
			modelServiceTiers = toolpolicy.ConnectionModelServiceTiers(*c)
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
	case clicatalog.BackendCodeBuddy:
		// Staging runs on the public site; a manual staging Agent keeps it.
		if site == string(codeBuddyRegionPublic) && strings.EqualFold(strings.TrimSpace(env[EnvCodeBuddyRegion]), string(codeBuddyRegionStaging)) {
			return
		}
		env[EnvCodeBuddyRegion] = site
	case clicatalog.BackendTrae:
		env[EnvTraeRegion] = site
	case clicatalog.BackendKimiCode:
		env[EnvKimiCodeRegion] = site
	case clicatalog.BackendUnset, clicatalog.BackendCursor, clicatalog.BackendClaudeCode,
		clicatalog.BackendOpenCode, clicatalog.BackendCodex, clicatalog.BackendDeepSeekHarness:
		// These tools have no configuration site override.
	}
}

func primaryOpenCodeEffort(backend string, resolved modelrouting.Resolved) string {
	if backend != string(clicatalog.BackendOpenCode) {
		return ""
	}
	id := strings.TrimSpace(resolved.Binding.ModelID)
	effort := strings.TrimSpace(resolved.Binding.ToolSettings.ModelEfforts[id])
	if !toolpolicy.ValidEffortToken(effort) {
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
		efforts := toolpolicy.ReasoningEfforts(string(resolved.Backend), id, resolved.Connection)
		if resolved.Backend == clicatalog.BackendOpenCode {
			efforts = toolpolicy.SessionEffortChoices(efforts, resolved.Binding.ToolSettings.ModelEfforts[id])
		}
		value := sandboxConfiguredModel{ID: id, Vendor: vendor, ReasoningEfforts: efforts, ServiceTiers: toolpolicy.ServiceTiers(string(resolved.Backend), id, resolved.Connection)}
		if resolved.Connection != nil && !toolpolicy.FixedEffortBinding(string(resolved.Backend), resolved.Connection) {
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

// ClearModelRoutingEnv removes coding authentication and model routing values.
func ClearModelRoutingEnv(env map[string]string) { envauth.ClearModelRoutingEnv(env) }

// ModelRoutingEnvKeys lists tool authentication and model-derived variables.
func ModelRoutingEnvKeys() []string { return envauth.ModelRoutingEnvKeys() }

// PrepareBoundAuth keeps the existing platform login contract and delegates
// explicit model connections to the in-sandbox adapter, which supports their
// protocol-specific authentication without pretending they are platform keys.
func PrepareBoundAuth(backend clicatalog.Backend, env map[string]string, workDir string, sharedWorkDir ...string) (map[string]string, error) {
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
func InstallBoundCodexLoginFile(backend clicatalog.Backend, home, body string, env map[string]string) error {
	if env[EnvModelConnection] != "" {
		return nil
	}
	return InstallCodexLoginFile(backend, home, body)
}

// CodexLoginCredentialID is the installation credential that supplied the Codex
// login, from the selected model configuration.
func CodexLoginCredentialID(env map[string]string) string {
	return strings.TrimSpace(env[EnvModelCredentialID])
}
