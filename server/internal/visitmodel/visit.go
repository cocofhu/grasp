package visitmodel

import (
	"errors"
	"strings"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/modelrouting"
	runapi "github.com/cocofhu/grasp/internal/run/api"
)

// These errors describe the state of the requested conversation visit.
var (
	ErrVisitNotStarted = errors.New("visit has no conversation yet")
	ErrVisitEnded      = errors.New("visit has ended")
)

// Visits implements the selection use case with the caller's existing model readers.
type Visits struct {
	Store              runapi.VisitSelectionStore
	Configuration      func(string) (modelrouting.Configuration, error)
	Connection         func(string) (modelrouting.Connection, error)
	ServiceTiers       func(configurationID, modelID string) []string
	ResolveServiceTier func(stored string, requested *string, tiers []string) (string, error)
}

type SelectedGroup struct {
	ConfigurationID string
	HasBinding      bool
	Backend         modelrouting.Backend
}

type SelectGroup func(configurationID string) (SelectedGroup, error)

// VisitModelChoice is the selection stored for one node visit. Empty model
// follows that visit's Agent primary model. It is not an Agent binding.
type VisitModelChoice struct {
	RunID                  string               `json:"runId"`
	NodeID                 string               `json:"nodeId"`
	Iteration              int                  `json:"iteration"`
	CurrentConfigurationID string               `json:"currentConfigurationId,omitempty"`
	CurrentModelID         string               `json:"currentModelId,omitempty"`
	CurrentModelSet        bool                 `json:"currentModelSet"`
	ReasoningEffort        string               `json:"reasoningEffort,omitempty"`
	ServiceTier            string               `json:"serviceTier"`
	ServiceTiers           []string             `json:"serviceTiers"`
	ModelNotice            apperr.Code          `json:"modelNotice,omitempty"`
	Backend                modelrouting.Backend `json:"backend,omitempty"`
}

func visitModelChoice(conv runapi.VisitSelection, backend modelrouting.Backend, tiers []string) VisitModelChoice {
	return VisitModelChoice{
		RunID: conv.RunID, NodeID: conv.NodeID, Iteration: conv.Iteration,
		CurrentConfigurationID: conv.CurrentConfigurationID, CurrentModelID: conv.CurrentModelID,
		CurrentModelSet: conv.CurrentModelSet, ReasoningEffort: conv.CurrentReasoningEffort,
		ServiceTier: conv.CurrentServiceTier, ServiceTiers: tiers,
		ModelNotice: conv.ModelNotice, Backend: backend,
	}
}

// GetVisitModel reads the choice for one visit. A missing conversation is not found.
func (v Visits) Get(runID, nodeID string, iteration int) (VisitModelChoice, error) {
	conv, err := v.load(runID, nodeID, iteration)
	if err != nil {
		return VisitModelChoice{}, err
	}
	return visitModelChoice(conv, modelrouting.BackendUnset, v.ServiceTiers(conv.CurrentConfigurationID, conv.CurrentModelID)), nil
}

// SetVisitModel stores the next chat turn's model. It does not touch the
// sandbox, the Agent binding, or the workflow definition. Omitted pointers
// keep the stored value. An empty model selects the primary model and an empty
// speed tier selects the standard tier.
func (v Visits) Set(choose SelectGroup, runID, nodeID string, iteration int, configurationID, modelID, effort, serviceTier *string) (VisitModelChoice, error) {
	conv, err := v.load(runID, nodeID, iteration)
	if err != nil {
		return VisitModelChoice{}, err
	}
	if conv.Done {
		return VisitModelChoice{}, ErrVisitEnded
	}
	nextConfig := conv.CurrentConfigurationID
	if !conv.CurrentModelSet {
		nextConfig = ""
	}
	if configurationID != nil {
		nextConfig = strings.TrimSpace(*configurationID)
	}
	nextModel := conv.CurrentModelID
	if !conv.CurrentModelSet {
		nextModel = ""
	}
	if modelID != nil {
		nextModel = strings.TrimSpace(*modelID)
	}
	nextEffort := conv.CurrentReasoningEffort
	if !conv.CurrentModelSet {
		nextEffort = ""
	}
	if effort != nil {
		nextEffort = strings.TrimSpace(*effort)
	}
	storedConfig, storedModel, storedEffort, backend, err := v.Accept(choose, nextConfig, nextModel, nextEffort)
	if err != nil {
		return VisitModelChoice{}, err
	}
	tiers := v.ServiceTiers(storedConfig, storedModel)
	storedTier, err := v.ResolveServiceTier(conv.CurrentServiceTier, serviceTier, tiers)
	if err != nil {
		return VisitModelChoice{}, err
	}
	fields := runapi.VisitModelFields{
		CurrentConfigurationID: storedConfig, CurrentModelID: storedModel, CurrentModelSet: true,
		CurrentReasoningEffort: storedEffort, CurrentServiceTier: storedTier,
	}
	if err := v.Store.Write(conv.ID, fields); err != nil {
		return VisitModelChoice{}, err
	}
	conv.VisitModelFields = fields
	return visitModelChoice(conv, backend, tiers), nil
}

func (v Visits) load(runID, nodeID string, iteration int) (runapi.VisitSelection, error) {
	if iteration < 1 {
		iteration = 1
	}
	conv, err := v.Store.Read(runID, nodeID, iteration)
	if err != nil {
		return runapi.VisitSelection{}, ErrVisitNotStarted
	}
	return conv, nil
}

// Accept validates a visit model against the effective Agent's group selection.
func (v Visits) Accept(choose SelectGroup, configurationID, modelID, effort string) (storedConfig, storedModel, storedEffort string, backend modelrouting.Backend, err error) {
	selected, err := choose(configurationID)
	if err != nil {
		return "", "", "", modelrouting.BackendUnset, err
	}
	if !selected.HasBinding {
		return "", "", "", modelrouting.BackendUnset, apperr.NewModelNotInConfiguration()
	}
	configuration, err := v.Configuration(selected.ConfigurationID)
	if err != nil || configuration.State != modelrouting.RoutingActive || configuration.Backend != modelrouting.Backend(strings.TrimSpace(string(selected.Backend))) {
		return "", "", "", modelrouting.BackendUnset, apperr.NewConfigurationUnavailable()
	}
	modelID = strings.TrimSpace(modelID)
	if modelID != "" && !modelrouting.AcceptsConfiguredModel(configuration.Binding, modelID) {
		return "", "", "", modelrouting.BackendUnset, apperr.NewModelNotInConfiguration()
	}
	if modelID != "" && configuration.Binding.Kind == modelrouting.BindingConnection {
		connection, connErr := v.Connection(configuration.Binding.ConnectionID)
		if connErr != nil || connection.State != modelrouting.RoutingActive || !modelrouting.ModelInCatalog(connection, modelID) {
			return "", "", "", modelrouting.BackendUnset, apperr.NewModelUnavailable()
		}
	}
	if modelID == strings.TrimSpace(configuration.Binding.ModelID) {
		modelID = ""
	}
	effort = strings.TrimSpace(effort)
	if err := v.acceptEffort(configuration, modelID, effort); err != nil {
		return "", "", "", modelrouting.BackendUnset, err
	}
	return configuration.ID, modelID, effort, configuration.Backend, nil
}

func (v Visits) acceptEffort(configuration modelrouting.Configuration, modelID, effort string) error {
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
			return apperr.NewReasoningEffortUnavailable()
		}
		connection = &loaded
	}
	for _, choice := range modelrouting.ReasoningEfforts(string(configuration.Backend), id, connection) {
		if choice == effort {
			return nil
		}
	}
	return apperr.NewReasoningEffortUnavailable()
}
