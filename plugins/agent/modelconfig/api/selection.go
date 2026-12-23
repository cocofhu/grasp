package api

import (
	"net/http"
	"slices"
	"strings"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/agent/api/agenterr"
	agentcodes "github.com/cocofhu/grasp/plugins/agent/api/errcodes"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/toolpolicy"
)

// Selection validates a model choice using the installation catalog, without
// starting a session or saving an override.
type Selection struct {
	Configuration func(string) (modelrouting.Configuration, error)
	Connection    func(string) (modelrouting.Connection, error)
}

// Accept verifies group, model and effort before a turn enters the queue.
func (v Selection) Accept(binding *modelrouting.AgentBinding, configurationID, modelID, effort string) (storedConfig, storedModel, storedEffort string, backend clicatalog.Backend, err error) {
	if err := modelrouting.ValidateConfigurationReference(binding); err != nil {
		return "", "", "", clicatalog.BackendUnset, apperr.Wrap(err, http.StatusBadRequest, agentcodes.AgentModelConfigurationInvalid, err.Error(), nil)
	}
	id := strings.TrimSpace(configurationID)
	if id == "" {
		id = binding.ConfigurationID
	}
	if !modelrouting.HasConfiguration(binding, id) {
		return "", "", "", clicatalog.BackendUnset, apperr.New(http.StatusBadRequest, agentcodes.ConfigurationNotBound, "model group is not bound to the agent", nil)
	}
	configuration, err := v.Configuration(id)
	if err != nil || configuration.State != modelrouting.RoutingActive {
		return "", "", "", clicatalog.BackendUnset, agenterr.NewConfigurationUnavailable()
	}
	modelID = strings.TrimSpace(modelID)
	if modelID != "" && !modelrouting.AcceptsConfiguredModel(configuration.Binding, modelID) {
		return "", "", "", clicatalog.BackendUnset, agenterr.NewModelNotInConfiguration()
	}
	if modelID != "" && configuration.Binding.Kind == modelrouting.BindingConnection {
		connection, connErr := v.Connection(configuration.Binding.ConnectionID)
		if connErr != nil || connection.State != modelrouting.RoutingActive || !modelrouting.ModelInCatalog(connection, modelID) {
			return "", "", "", clicatalog.BackendUnset, agenterr.NewModelUnavailable()
		}
	}
	if modelID == strings.TrimSpace(configuration.Binding.ModelID) {
		modelID = ""
	}
	effort = strings.TrimSpace(effort)
	if err := v.acceptEffort(configuration, modelID, effort); err != nil {
		return "", "", "", clicatalog.BackendUnset, err
	}
	return configuration.ID, modelID, effort, configuration.Backend, nil
}

func (v Selection) acceptEffort(configuration modelrouting.Configuration, modelID, effort string) error {
	if effort == "" {
		return nil
	}
	id := modelID
	if id == "" {
		id = strings.TrimSpace(configuration.Binding.ModelID)
	}
	var connection *modelrouting.Connection
	if configuration.Binding.Kind == modelrouting.BindingConnection {
		loaded, err := v.Connection(configuration.Binding.ConnectionID)
		if err != nil || loaded.State != modelrouting.RoutingActive {
			return agenterr.NewReasoningEffortUnavailable()
		}
		connection = &loaded
	}
	for _, choice := range toolpolicy.ReasoningEfforts(string(configuration.Backend), id, connection) {
		if choice == effort {
			return nil
		}
	}
	return agenterr.NewReasoningEffortUnavailable()
}

func serviceTierUnavailable() error {
	return apperr.New(http.StatusBadRequest, agentcodes.ServiceTierUnavailable, "the selected model does not support this speed tier", nil)
}

// ConfiguredServiceTiers never returns nil so API views always carry a list.
func (v Selection) ConfiguredServiceTiers(configurationID, modelID string) []string {
	if v.Configuration == nil || strings.TrimSpace(configurationID) == "" {
		return []string{}
	}
	configuration, err := v.Configuration(configurationID)
	if err != nil || configuration.State != modelrouting.RoutingActive {
		return []string{}
	}
	binding := configuration.Binding
	modelID = strings.TrimSpace(modelID)
	if modelID == "" {
		modelID = strings.TrimSpace(binding.ModelID)
	}
	if !modelrouting.AcceptsConfiguredModel(binding, modelID) {
		return []string{}
	}
	var connection *modelrouting.Connection
	switch binding.Kind {
	case modelrouting.BindingConnection:
		loaded, err := v.Connection(binding.ConnectionID)
		if err != nil {
			return []string{}
		}
		connection = &loaded
	case modelrouting.BindingPlatform:
	default:
		return []string{}
	}
	if tiers := toolpolicy.ServiceTiers(string(configuration.Backend), modelID, connection); tiers != nil {
		return tiers
	}
	return []string{}
}

// ResolveServiceTier applies an optional request to the stored tier. Nil keeps
// the stored tier while the model still offers it; empty is the standard tier.
func ResolveServiceTier(stored string, requested *string, tiers []string) (string, error) {
	tier := strings.TrimSpace(stored)
	if requested != nil {
		tier = strings.TrimSpace(*requested)
		if tier != "" && !slices.Contains(tiers, tier) {
			return "", serviceTierUnavailable()
		}
	}
	if !slices.Contains(tiers, tier) {
		tier = ""
	}
	return tier, nil
}
