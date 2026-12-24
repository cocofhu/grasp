// Package modelrouting defines tool-independent model connections and bindings.
// It contains no secret persistence or CLI execution logic.
package modelrouting

import (
	"time"

	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"
)

const (
	ProtocolChat      = "openai-chat-completions"
	ProtocolResponses = "openai-responses"
	ProtocolAnthropic = "anthropic-messages"
)

type ToolSettings struct {
	ModelRoles   map[string]string `json:"modelRoles,omitempty"`
	RouteProfile string            `json:"routeProfile,omitempty"`
	// ModelEfforts stores one reasoning variant per selected OpenCode model.
	// An omitted key is the default and is not sent to OpenCode. A stored value
	// is a catalog variant or the single custom variant for that model.
	ModelEfforts map[string]string `json:"modelEfforts,omitempty"`
	// Site is the vendor site a platform credential belongs to. When set it
	// overrides the Agent's site settings.
	Site string `json:"site,omitempty"`
}

// Binding is the concrete platform account or connection saved in a configuration.
type Binding struct {
	Kind         BindingKind `json:"kind"`
	CredentialID string      `json:"credentialId,omitempty"`
	ConnectionID string      `json:"connectionId,omitempty"`
	ModelID      string      `json:"modelId,omitempty"`
	// AuxiliaryModelIDs are extra models the user may switch to. Order is the
	// display order. ModelID stays the primary and is the only model automation uses.
	AuxiliaryModelIDs []string     `json:"auxiliaryModelIds,omitempty"`
	ToolSettings      ToolSettings `json:"toolSettings"`
}

// Configuration saves a coding tool and its complete, concrete model binding.
// It contains references only; the secret is resolved separately for each run.
type Configuration struct {
	ID        string             `json:"id"`
	Name      string             `json:"name"`
	Backend   clicatalog.Backend `json:"backend"`
	Binding   Binding            `json:"binding"`
	State     RoutingState       `json:"state"`
	Revision  uint64             `json:"revision"`
	CreatedAt time.Time          `json:"createdAt"`
	UpdatedAt time.Time          `json:"updatedAt"`
}

type Auth struct {
	Scheme     AuthScheme `json:"scheme"`
	HeaderName string     `json:"headerName,omitempty"`
}

type Service struct {
	Region  string `json:"region,omitempty"`
	Product string `json:"product,omitempty"`
}

type ModelCapabilities struct {
	ToolCalls *bool `json:"toolCalls,omitempty"`
	Vision    *bool `json:"vision,omitempty"`
	Reasoning *bool `json:"reasoning,omitempty"`
}

type Model struct {
	ID               string            `json:"id"`
	Name             string            `json:"name,omitempty"`
	Source           CatalogSource     `json:"source"`
	Capabilities     ModelCapabilities `json:"capabilities"`
	Input            []string          `json:"input,omitempty"`
	ContextWindow    int               `json:"contextWindow,omitempty"`
	MaxTokens        int               `json:"maxTokens,omitempty"`
	ReasoningEfforts []string          `json:"reasoningEfforts,omitempty"`
}

type Connection struct {
	ID           string       `json:"id"`
	Name         string       `json:"name"`
	ProviderID   string       `json:"providerId"`
	Protocol     string       `json:"protocol"`
	BaseURL      string       `json:"baseUrl"`
	CredentialID string       `json:"credentialId"`
	Auth         Auth         `json:"auth"`
	Service      Service      `json:"service"`
	Models       []Model      `json:"models"`
	State        RoutingState `json:"state"`
	Revision     uint64       `json:"revision"`
	CreatedAt    time.Time    `json:"createdAt"`
	UpdatedAt    time.Time    `json:"updatedAt"`
	// Read-only capabilities derived from the endpoint and saved model IDs.
	ModelServiceTiers map[string][]string `json:"modelServiceTiers,omitempty"`
}

// Resolved exists only while assembling a run. JSON never contains its secret.
type Resolved struct {
	Backend        clicatalog.Backend           `json:"backend"`
	Binding        Binding                      `json:"binding"`
	Connection     *Connection                  `json:"connection,omitempty"`
	CredentialID   string                       `json:"credentialId"`
	SecretKind     envauth.CredentialSecretKind `json:"secretKind"`
	SecretRevision uint64                       `json:"secretRevision"`
	Secret         string                       `json:"-"`
}
