package app

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	credentialapi "github.com/cocofhu/grasp/plugins/agent/credentials/api"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/toolpolicy"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/internal/store"
)

const (
	httpSchemeHTTP  = "http"
	httpSchemeHTTPS = "https"
)

type modelCredentialReader interface {
	ModelCredential(ctx context.Context, id, expectedTool string) (credentialapi.ModelCredential, error)
}

type ModelConnectionService struct {
	rows        *store.Store
	credentials modelCredentialReader
	write       api.ConnectionWrite
}

func NewModelConnectionService(rows *store.Store, credentials modelCredentialReader, write api.ConnectionWrite) *ModelConnectionService {
	if write == nil {
		write = func(context.Context, string, func(context.Context) error) error {
			return errors.New("connection writes are not configured")
		}
	}
	return &ModelConnectionService{rows: rows, credentials: credentials, write: write}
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
	return s.get(context.Background(), id)
}

func (s *ModelConnectionService) get(ctx context.Context, id string) (modelrouting.Connection, error) {
	row, err := s.rows.GetConnection(ctx, strings.TrimSpace(id))
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return modelrouting.Connection{}, api.ErrModelConnectionNotFound
		}
		return modelrouting.Connection{}, err
	}
	return withModelServiceTiers(modelrouting.Connection(row)), nil
}

func withModelServiceTiers(connection modelrouting.Connection) modelrouting.Connection {
	connection.ModelServiceTiers = toolpolicy.ConnectionModelServiceTiers(connection)
	return connection
}

func (s *ModelConnectionService) Create(connection modelrouting.Connection) (modelrouting.Connection, error) {
	connection.ID = "conn-" + uuid.NewString()[:12]
	connection.Revision = 1
	now := s.rows.Now()
	connection.CreatedAt, connection.UpdatedAt = now, now
	if err := s.validateConnection(context.Background(), &connection); err != nil {
		return modelrouting.Connection{}, err
	}
	row := (*store.ModelConnection)(&connection)
	if err := s.write(context.Background(), connection.CredentialID, func(ctx context.Context) error {
		return s.rows.CreateConnection(ctx, row)
	}); err != nil {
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
	if err := s.validateConnection(context.Background(), &connection); err != nil {
		return modelrouting.Connection{}, err
	}
	row := (*store.ModelConnection)(&connection)
	if err := s.write(context.Background(), connection.CredentialID, func(ctx context.Context) error {
		return s.rows.SaveConnection(ctx, row)
	}); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return modelrouting.Connection{}, api.ErrModelConnectionNotFound
		}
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

func (s *ModelConnectionService) validateConnection(ctx context.Context, c *modelrouting.Connection) error {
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
	if _, err := s.modelCredential(ctx, c.CredentialID); err != nil {
		return fmt.Errorf("%w: %w", api.ErrModelConnectionInvalid, err)
	}
	return normalizeConnectionModels(c)
}

func normalizeConnectionModels(c *modelrouting.Connection) error {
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

func (s *ModelConnectionService) modelCredential(ctx context.Context, id string) (credentialapi.ModelCredential, error) {
	account, err := s.credentials.ModelCredential(ctx, strings.TrimSpace(id), "")
	if err != nil {
		return account, err
	}
	if !account.Current || account.Purpose != envauth.CredentialPurposeModelAPI {
		return account, fmt.Errorf("model connection requires a model_api credential")
	}
	return account, nil
}

// ResolveConfiguration loads the current configuration and checks its tool
// before resolving any credential.
func (s *ModelConnectionService) ResolveConfiguration(backend string, ref modelrouting.AgentBinding) (modelrouting.Resolved, error) {
	if err := modelrouting.ValidateConfigurationReference(&ref); err != nil {
		return modelrouting.Resolved{}, fmt.Errorf("%w: %w", api.ErrModelBindingInvalid, err)
	}
	configuration, err := readConfiguration(s.rows, ref.ConfigurationID)
	if err != nil {
		return modelrouting.Resolved{}, fmt.Errorf("%w: %w", api.ErrModelBindingInvalid, err)
	}
	if configuration.State != modelrouting.RoutingActive || configuration.Backend != clicatalog.Backend(backend) {
		return modelrouting.Resolved{}, fmt.Errorf("%w: model configuration is disabled or belongs to a different coding tool", api.ErrModelBindingInvalid)
	}
	return s.Resolve(backend, configuration.Binding)
}

// Resolve validates the concrete provider binding of a model configuration.
func (s *ModelConnectionService) Resolve(backend string, binding modelrouting.Binding) (modelrouting.Resolved, error) {
	resolved := modelrouting.Resolved{Backend: clicatalog.Backend(backend), Binding: binding}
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
		account, err = s.modelCredential(context.Background(), connection.CredentialID)
	} else if binding.Kind == modelrouting.BindingPlatform {
		account, err = s.credentials.ModelCredential(context.Background(), binding.CredentialID, backend)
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
	if err := toolpolicy.ValidateBinding(backend, binding, resolved.Connection); err != nil {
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
	resolved.SecretKind = account.SecretKind
	if binding.Kind == modelrouting.BindingConnection || resolved.Backend != clicatalog.BackendCodex {
		if resolved.SecretKind != envauth.CredentialSecretKindAPIKey && resolved.SecretKind != envauth.CredentialSecretKindToken {
			return resolved, fmt.Errorf("%w: credential has an incompatible secret kind", api.ErrModelBindingInvalid)
		}
	} else if resolved.SecretKind != envauth.CredentialSecretKindLoginFile {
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
