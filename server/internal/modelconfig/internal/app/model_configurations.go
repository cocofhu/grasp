package app

import (
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/cocofhu/grasp/internal/modelconfig/api"
	"github.com/cocofhu/grasp/internal/modelconfig/internal/store"
	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type ModelConfigurationService struct {
	rows        *store.Store
	connections api.BindingResolver
}

func NewModelConfigurationService(rows *store.Store, connections api.BindingResolver) *ModelConfigurationService {
	return &ModelConfigurationService{rows: rows, connections: connections}
}

func (s *ModelConfigurationService) List() ([]modelrouting.Configuration, error) {
	rows, err := s.rows.ListConfigurations()
	if err != nil {
		return nil, err
	}
	items := make([]modelrouting.Configuration, 0, len(rows))
	for _, row := range rows {
		items = append(items, modelrouting.Configuration(row))
	}
	return items, nil
}

func (s *ModelConfigurationService) Get(id string) (modelrouting.Configuration, error) {
	return readConfiguration(s.rows, id)
}

func readConfiguration(rows *store.Store, id string) (modelrouting.Configuration, error) {
	row, err := rows.GetConfiguration(strings.TrimSpace(id))
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return modelrouting.Configuration{}, api.ErrModelConfigurationNotFound
		}
		return modelrouting.Configuration{}, err
	}
	return modelrouting.Configuration(row), nil
}

func (s *ModelConfigurationService) Create(configuration modelrouting.Configuration) (modelrouting.Configuration, error) {
	configuration.ID = "model-" + uuid.NewString()[:12]
	configuration.Revision = 1
	now := s.rows.Now()
	configuration.CreatedAt, configuration.UpdatedAt = now, now
	if err := s.validate(&configuration); err != nil {
		return modelrouting.Configuration{}, err
	}
	row := store.ModelConfiguration(configuration)
	if err := s.rows.CreateConfiguration(&row); err != nil {
		return modelrouting.Configuration{}, err
	}
	return modelrouting.Configuration(row), nil
}

func (s *ModelConfigurationService) Update(id string, configuration modelrouting.Configuration) (modelrouting.Configuration, error) {
	current, err := s.Get(id)
	if err != nil {
		return modelrouting.Configuration{}, err
	}
	if configuration.Backend == modelrouting.BackendUnset {
		configuration.Backend = current.Backend
	}
	if modelrouting.Backend(strings.TrimSpace(string(configuration.Backend))) != current.Backend {
		return modelrouting.Configuration{}, fmt.Errorf("%w: coding tool cannot change after creation", api.ErrModelConfigurationInvalid)
	}
	if configuration.State == modelrouting.RoutingStateUnset {
		configuration.State = current.State
	}
	configuration.ID, configuration.CreatedAt = current.ID, current.CreatedAt
	configuration.Revision, configuration.UpdatedAt = current.Revision+1, s.rows.Now()
	configuration.Name = strings.TrimSpace(configuration.Name)
	configuration.Backend = modelrouting.Backend(strings.TrimSpace(string(configuration.Backend)))
	// Turning off an unchanged configuration must remain possible after its
	// referenced key/connection has been removed or revoked. Creation, enabling
	// and route edits still require a currently usable concrete binding.
	disableOnly := current.State == modelrouting.RoutingActive && configuration.State == modelrouting.RoutingDisabled && configuration.Name == current.Name && reflect.DeepEqual(configuration.Binding, current.Binding)
	if !disableOnly {
		if err := s.validate(&configuration); err != nil {
			return modelrouting.Configuration{}, err
		}
	}
	row := store.ModelConfiguration(configuration)
	if err := s.rows.SaveConfiguration(&row); err != nil {
		return modelrouting.Configuration{}, err
	}
	return modelrouting.Configuration(row), nil
}

func (s *ModelConfigurationService) Delete(id string) error {
	deleted, err := s.rows.DeleteConfiguration(strings.TrimSpace(id))
	if err != nil {
		return err
	}
	if deleted == 0 {
		return api.ErrModelConfigurationNotFound
	}
	return nil
}

func (s *ModelConfigurationService) validate(configuration *modelrouting.Configuration) error {
	configuration.Name = strings.TrimSpace(configuration.Name)
	configuration.Backend = modelrouting.Backend(strings.TrimSpace(string(configuration.Backend)))
	if configuration.Name == "" || configuration.Backend == modelrouting.BackendUnset {
		return fmt.Errorf("%w: name and backend are required", api.ErrModelConfigurationInvalid)
	}
	if configuration.State == modelrouting.RoutingStateUnset {
		configuration.State = modelrouting.RoutingActive
	}
	if configuration.State != modelrouting.RoutingActive && configuration.State != modelrouting.RoutingDisabled {
		return fmt.Errorf("%w: state must be active or disabled", api.ErrModelConfigurationInvalid)
	}
	if configuration.Binding.Kind != modelrouting.BindingPlatform && configuration.Binding.Kind != modelrouting.BindingConnection {
		return fmt.Errorf("%w: a concrete platform or connection binding is required", api.ErrModelConfigurationInvalid)
	}
	if configuration.Binding.ConfigurationID != "" || len(configuration.Binding.ConfigurationIDs) != 0 || configuration.Binding.AllConfigurations {
		return fmt.Errorf("%w: concrete model groups cannot reference other configurations", api.ErrModelConfigurationInvalid)
	}
	if err := modelrouting.NormalizeAuxiliaryModels(&configuration.Binding); err != nil {
		return fmt.Errorf("%w: %w", api.ErrModelConfigurationInvalid, err)
	}
	resolved, err := s.connections.Resolve(string(configuration.Backend), configuration.Binding)
	if err != nil {
		return fmt.Errorf("%w: %w", api.ErrModelConfigurationInvalid, err)
	}
	// Auxiliary models must belong to the same connection at save time. A later
	// catalog removal does not fail automation: only the primary model is required
	// to run, and a missing auxiliary is shown as unavailable instead.
	if resolved.Connection != nil {
		for _, id := range configuration.Binding.AuxiliaryModelIDs {
			if !modelrouting.ModelInCatalog(*resolved.Connection, id) {
				return fmt.Errorf("%w: auxiliary model %s is absent from this connection", api.ErrModelConfigurationInvalid, id)
			}
		}
	}
	return nil
}
