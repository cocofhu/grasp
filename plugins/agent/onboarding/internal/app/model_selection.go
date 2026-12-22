package app

import (
	"errors"
	"strings"

	modelconfigapi "github.com/cocofhu/grasp/plugins/agent/modelconfig/api"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/plugins/agent/onboarding/api"
)

// ModelSelection reads the selected configuration and checks its connection.
type ModelSelection struct {
	configurations modelconfigapi.ConfigurationReader
	resolve        func(string, modelrouting.AgentBinding) (modelrouting.Resolved, error)
}

func NewModelSelection(configurations modelconfigapi.ConfigurationReader, resolve func(string, modelrouting.AgentBinding) (modelrouting.Resolved, error)) *ModelSelection {
	return &ModelSelection{configurations: configurations, resolve: resolve}
}

// requireModelConfiguration validates an explicit, active configuration and its dependencies.
func (s *ModelSelection) requireModelConfiguration(id string) (modelrouting.Configuration, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return modelrouting.Configuration{}, api.ErrOnboardingModelRequired
	}
	if s == nil {
		return modelrouting.Configuration{}, errors.New("credential service unavailable")
	}
	configuration, err := s.configurations.Get(id)
	if err != nil {
		return modelrouting.Configuration{}, err
	}
	_, err = s.resolve(string(configuration.Backend), modelrouting.AgentBinding{Kind: modelrouting.BindingConfiguration, ConfigurationID: id})
	return configuration, err
}

func (s *ModelSelection) requireModelConfigurationSet(defaultID string, ids []string) (modelrouting.Configuration, error) {
	ref := &modelrouting.AgentBinding{Kind: modelrouting.BindingConfiguration, ConfigurationID: defaultID, ConfigurationIDs: ids}
	if len(ids) > 0 {
		if err := modelrouting.ValidateConfigurationReference(ref); err != nil {
			return modelrouting.Configuration{}, err
		}
	}
	configuration, err := s.requireModelConfiguration(defaultID)
	if err != nil {
		return modelrouting.Configuration{}, err
	}
	for _, id := range modelrouting.ConfigurationIDs(ref) {
		if id != defaultID {
			if _, err := s.requireModelConfiguration(id); err != nil {
				return modelrouting.Configuration{}, err
			}
		}
	}
	return configuration, nil
}
