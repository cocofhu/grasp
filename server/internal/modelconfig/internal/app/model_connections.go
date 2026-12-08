package app

import (
	"errors"
	"fmt"
	"net/url"
	"strings"

	credentialapi "github.com/cocofhu/grasp/internal/credential/api"
	"github.com/cocofhu/grasp/internal/envauth"
	"github.com/cocofhu/grasp/internal/modelconfig/api"
	"github.com/cocofhu/grasp/internal/modelconfig/internal/store"
	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	httpSchemeHTTP  = "http"
	httpSchemeHTTPS = "https"
)

type modelCredentialReader interface {
	ModelCredential(id, expectedTool string) (credentialapi.ModelCredential, error)
}

type ModelConnectionService struct {
	rows        *store.Store
	credentials modelCredentialReader
}

func NewModelConnectionService(rows *store.Store, credentials modelCredentialReader) *ModelConnectionService {
	return &ModelConnectionService{rows: rows, credentials: credentials}
}

func (s *ModelConnectionService) List() ([]modelrouting.Connection, error) {
	rows, err := s.rows.ListConnections()
	if err != nil {
		return nil, err
	}
	connections := make([]modelrouting.Connection, 0, len(rows))
	for _, row := range rows {
		connections = append(connections, withModelServiceTiers(modelrouting.Connection(row)))
	}
	return connections, nil
}

func (s *ModelConnectionService) Get(id string) (modelrouting.Connection, error) {
	row, err := s.rows.GetConnection(strings.TrimSpace(id))
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return modelrouting.Connection{}, api.ErrModelConnectionNotFound
		}
		return modelrouting.Connection{}, err
	}
	return withModelServiceTiers(modelrouting.Connection(row)), nil
}

func withModelServiceTiers(connection modelrouting.Connection) modelrouting.Connection {
	connection.ModelServiceTiers = modelrouting.ConnectionModelServiceTiers(connection)
	return connection
}

func (s *ModelConnectionService) Create(connection modelrouting.Connection) (modelrouting.Connection, error) {
	connection.ID = "conn-" + uuid.NewString()[:12]
	connection.Revision = 1
	now := s.rows.Now()
	connection.CreatedAt, connection.UpdatedAt = now, now
	if err := s.validateConnection(&connection); err != nil {
		return modelrouting.Connection{}, err
	}
	row := (*store.ModelConnection)(&connection)
	if err := s.rows.CreateConnection(row); err != nil {
		return modelrouting.Connection{}, err
	}
	return withModelServiceTiers(connection), nil
}

func (s *ModelConnectionService) Update(id string, connection modelrouting.Connection) (modelrouting.Connection, error) {
	current, err := s.Get(id)
	if err != nil {
		return modelrouting.Connection{}, err
	}
	connection.ID, connection.CreatedAt = current.ID, current.CreatedAt
	connection.Revision, connection.UpdatedAt = current.Revision+1, s.rows.Now()
	if err := s.validateConnection(&connection); err != nil {
		return modelrouting.Connection{}, err
	}
	row := (*store.ModelConnection)(&connection)
	if err := s.rows.SaveConnection(row); err != nil {
		return modelrouting.Connection{}, err
	}
	return withModelServiceTiers(connection), nil
}

func (s *ModelConnectionService) Delete(id string) error {
	deleted, err := s.rows.DeleteConnection(strings.TrimSpace(id))
	if err != nil {
		return err
	}
	if deleted == 0 {
		return api.ErrModelConnectionNotFound
	}
	return nil
}

func (s *ModelConnectionService) validateConnection(c *modelrouting.Connection) error {
	c.Name, c.ProviderID = strings.TrimSpace(c.Name), strings.TrimSpace(c.ProviderID)
	c.BaseURL = strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	c.CredentialID = strings.TrimSpace(c.CredentialID)
	if c.Name == "" || c.ProviderID == "" {
		return fmt.Errorf("%w: name and providerId are required", api.ErrModelConnectionInvalid)
	}
	if c.Protocol != modelrouting.ProtocolChat && c.Protocol != modelrouting.ProtocolResponses && c.Protocol != modelrouting.ProtocolAnthropic {
		return fmt.Errorf("%w: unsupported protocol", api.ErrModelConnectionInvalid)
	}
	u, err := url.Parse(c.BaseURL)
	if err != nil || u.Host == "" || (u.Scheme != httpSchemeHTTP && u.Scheme != httpSchemeHTTPS) || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("%w: baseUrl must be an HTTP(S) base URL without credentials, query or fragment", api.ErrModelConnectionInvalid)
	}
	if c.Auth.Scheme == modelrouting.AuthSchemeUnset {
		c.Auth.Scheme = modelrouting.AuthBearer
		if c.Protocol == modelrouting.ProtocolAnthropic {
			c.Auth.Scheme = modelrouting.AuthAPIKey
		}
	}
	if c.Auth.Scheme != modelrouting.AuthBearer && c.Auth.Scheme != modelrouting.AuthAPIKey {
		return fmt.Errorf("%w: unsupported authentication scheme", api.ErrModelConnectionInvalid)
	}
	if c.Auth.HeaderName != "" {
		return fmt.Errorf("%w: custom authentication headers are not supported", api.ErrModelConnectionInvalid)
	}
	if c.State == modelrouting.RoutingStateUnset {
		c.State = modelrouting.RoutingActive
	}
	if c.State != modelrouting.RoutingActive && c.State != modelrouting.RoutingDisabled {
		return fmt.Errorf("%w: unsupported state", api.ErrModelConnectionInvalid)
	}
	if _, err := s.modelCredential(c.CredentialID); err != nil {
		return fmt.Errorf("%w: %w", api.ErrModelConnectionInvalid, err)
	}
	if c.Models == nil {
		c.Models = []modelrouting.Model{}
	}
	seen := map[string]bool{}
	for i := range c.Models {
		model := &c.Models[i]
		model.ID, model.Name = strings.TrimSpace(model.ID), strings.TrimSpace(model.Name)
		if model.ID == "" || seen[model.ID] {
			return fmt.Errorf("%w: model IDs must be nonempty and unique", api.ErrModelConnectionInvalid)
		}
		seen[model.ID] = true
		if model.Source == modelrouting.CatalogSourceUnset {
			model.Source = modelrouting.CatalogSourceManual
		}
		if model.Source != modelrouting.CatalogSourceManual && model.Source != modelrouting.CatalogSourceDiscovered {
			return fmt.Errorf("%w: unsupported model source", api.ErrModelConnectionInvalid)
		}
		if model.ContextWindow < 0 || model.MaxTokens < 0 {
			return fmt.Errorf("%w: model token limits must be positive", api.ErrModelConnectionInvalid)
		}
		for _, input := range model.Input {
			if input != string(modelrouting.InputText) && input != string(modelrouting.InputImage) {
				return fmt.Errorf("%w: unsupported model input", api.ErrModelConnectionInvalid)
			}
		}
	}
	return nil
}

func (s *ModelConnectionService) modelCredential(id string) (credentialapi.ModelCredential, error) {
	account, err := s.credentials.ModelCredential(strings.TrimSpace(id), "")
	if err != nil {
		return account, err
	}
	if !account.Current || account.Purpose != envauth.CredentialPurposeModelAPI {
		return account, fmt.Errorf("model connection requires a model_api credential")
	}
	return account, nil
}

// Resolve expands a named configuration or validates its concrete internal source.
// No key, model or connection fallback occurs here.
func (s *ModelConnectionService) Resolve(backend string, binding modelrouting.Binding) (modelrouting.Resolved, error) {
	resolved := modelrouting.Resolved{Backend: modelrouting.Backend(backend), Binding: binding}
	if binding.Kind == modelrouting.BindingConfiguration {
		if binding.ConfigurationID == "" || binding.CredentialID != "" || binding.ConnectionID != "" || binding.ModelID != "" || len(binding.AuxiliaryModelIDs) != 0 || len(binding.ToolSettings.ModelRoles) != 0 || binding.ToolSettings.RouteProfile != "" || len(binding.ToolSettings.ModelEfforts) != 0 || binding.ToolSettings.Site != "" {
			return resolved, fmt.Errorf("%w: configuration binding requires only configurationId", api.ErrModelBindingInvalid)
		}
		if err := modelrouting.ValidateConfigurationReference(&binding); err != nil {
			return resolved, fmt.Errorf("%w: %w", api.ErrModelBindingInvalid, err)
		}
		configuration, err := readConfiguration(s.rows, binding.ConfigurationID)
		if err != nil {
			return resolved, fmt.Errorf("%w: %w", api.ErrModelBindingInvalid, err)
		}
		if configuration.State != modelrouting.RoutingActive || configuration.Backend != resolved.Backend {
			return resolved, fmt.Errorf("%w: model configuration is disabled or belongs to a different coding tool", api.ErrModelBindingInvalid)
		}
		if configuration.Binding.Kind != modelrouting.BindingPlatform && configuration.Binding.Kind != modelrouting.BindingConnection {
			return resolved, fmt.Errorf("%w: model configuration must contain a concrete binding", api.ErrModelBindingInvalid)
		}
		concrete, err := s.Resolve(backend, configuration.Binding)
		return concrete, err
	}
	var account credentialapi.ModelCredential
	var err error
	if binding.Kind == modelrouting.BindingConnection {
		connection, getErr := s.Get(binding.ConnectionID)
		if getErr != nil {
			return resolved, getErr
		}
		resolved.Connection = &connection
		if connection.State != modelrouting.RoutingActive {
			return resolved, fmt.Errorf("%w: connection is not active", api.ErrModelBindingInvalid)
		}
		account, err = s.modelCredential(connection.CredentialID)
	} else if binding.Kind == modelrouting.BindingPlatform {
		account, err = s.credentials.ModelCredential(binding.CredentialID, backend)
		if err == nil && (!account.Current || account.Purpose != envauth.CredentialPurposeToolAuth || !account.MatchesTool) {
			err = fmt.Errorf("platform credential does not match coding tool")
		}
	} else {
		return resolved, fmt.Errorf("%w: concrete binding is required", api.ErrModelBindingInvalid)
	}
	if normErr := modelrouting.NormalizeAuxiliaryModels(&binding); normErr != nil {
		return resolved, fmt.Errorf("%w: %w", api.ErrModelBindingInvalid, normErr)
	}
	resolved.Binding = binding
	if err != nil {
		return resolved, fmt.Errorf("%w: %w", api.ErrModelBindingInvalid, err)
	}
	if err := modelrouting.ValidateBinding(backend, binding, resolved.Connection); err != nil {
		return resolved, fmt.Errorf("%w: %w", api.ErrModelBindingInvalid, err)
	}
	if resolved.Connection != nil {
		if err := validateResolvedModels(binding, *resolved.Connection); err != nil {
			return resolved, err
		}
	}
	if !account.Enabled || account.RevokedAt != nil || !account.HasNonBlankSecret {
		return resolved, fmt.Errorf("%w: credential is cleared, revoked or disabled", api.ErrModelBindingInvalid)
	}
	secret, err := account.DecryptSecret()
	if err != nil || strings.TrimSpace(secret) == "" {
		return resolved, fmt.Errorf("%w: credential could not be decrypted", api.ErrModelBindingInvalid)
	}
	resolved.SecretKind = string(account.SecretKind)
	if binding.Kind == modelrouting.BindingConnection || resolved.Backend != modelrouting.BackendCodex {
		if resolved.SecretKind != string(envauth.CredentialSecretKindAPIKey) && resolved.SecretKind != string(envauth.CredentialSecretKindToken) {
			return resolved, fmt.Errorf("%w: credential has an incompatible secret kind", api.ErrModelBindingInvalid)
		}
	} else if resolved.SecretKind != string(envauth.CredentialSecretKindLoginFile) {
		return resolved, fmt.Errorf("%w: Codex requires a login file", api.ErrModelBindingInvalid)
	}
	resolved.CredentialID, resolved.SecretRevision, resolved.Secret = account.ID, account.SecretRevision, secret
	return resolved, nil
}

func validateResolvedModels(binding modelrouting.Binding, connection modelrouting.Connection) error {
	modelsByID := map[string]modelrouting.Model{}
	for _, model := range connection.Models {
		modelsByID[model.ID] = model
	}
	selected, exists := modelsByID[binding.ModelID]
	if !exists {
		return fmt.Errorf("%w: selected model is absent from this connection", api.ErrModelBindingInvalid)
	}
	if selected.Capabilities.ToolCalls != nil && !*selected.Capabilities.ToolCalls {
		return fmt.Errorf("%w: selected model does not support tools", api.ErrModelBindingInvalid)
	}
	for _, modelID := range binding.ToolSettings.ModelRoles {
		if _, exists := modelsByID[modelID]; !exists {
			return fmt.Errorf("%w: role model is absent from this connection", api.ErrModelBindingInvalid)
		}
	}
	return nil
}
