package services

import (
	"net/http"
	"strings"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/cocofhu/grasp/internal/models"
	"gorm.io/gorm"
)

// VisitModelChoice is the selection stored for one node visit. Empty model
// follows that visit's Agent primary model. It is not an Agent binding.
type VisitModelChoice struct {
	RunID                  string            `json:"runId"`
	NodeID                 string            `json:"nodeId"`
	Iteration              int               `json:"iteration"`
	CurrentConfigurationID string            `json:"currentConfigurationId,omitempty"`
	CurrentModelID         string            `json:"currentModelId,omitempty"`
	CurrentModelSet        bool              `json:"currentModelSet"`
	ReasoningEffort        string            `json:"reasoningEffort,omitempty"`
	ServiceTier            string            `json:"serviceTier"`
	ServiceTiers           []string          `json:"serviceTiers"`
	ModelNotice            apperr.Code       `json:"modelNotice,omitempty"`
	Backend                models.AcpBackend `json:"backend,omitempty"`
}

func visitModelChoice(conv models.ReactConversation, backend models.AcpBackend, tiers []string) VisitModelChoice {
	return VisitModelChoice{
		RunID: conv.RunID, NodeID: conv.NodeID, Iteration: conv.Iteration,
		CurrentConfigurationID: conv.CurrentConfigurationID, CurrentModelID: conv.CurrentModelID,
		CurrentModelSet: conv.CurrentModelSet, ReasoningEffort: conv.CurrentReasoningEffort,
		ServiceTier: conv.CurrentServiceTier, ServiceTiers: tiers,
		ModelNotice: conv.ModelNotice, Backend: backend,
	}
}

// GetVisitModel reads the choice for one visit. A missing conversation is not found.
func GetVisitModel(db *gorm.DB, runID, nodeID string, iteration int) (VisitModelChoice, error) {
	conv, err := loadVisitConversation(db, runID, nodeID, iteration)
	if err != nil {
		return VisitModelChoice{}, err
	}
	return visitModelChoice(conv, models.AcpBackendUnset, configuredServiceTiers(db, conv.CurrentConfigurationID, conv.CurrentModelID)), nil
}

// SetVisitModel stores the next chat turn's model. It does not touch the
// sandbox, the Agent binding, or the workflow definition. Omitted pointers
// keep the stored value. An empty model selects the primary model and an empty
// speed tier selects the standard tier.
func SetVisitModel(db *gorm.DB, agent Agent, runID, nodeID string, iteration int, configurationID, modelID, effort, serviceTier *string) (VisitModelChoice, error) {
	conv, err := loadVisitConversation(db, runID, nodeID, iteration)
	if err != nil {
		return VisitModelChoice{}, err
	}
	if conv.Done {
		return VisitModelChoice{}, soloErr(http.StatusConflict, apperr.VisitEnded, "visit has ended")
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
	storedConfig, storedModel, storedEffort, backend, err := acceptVisitSelection(db, agent, nextConfig, nextModel, nextEffort)
	if err != nil {
		return VisitModelChoice{}, err
	}
	tiers := configuredServiceTiers(db, storedConfig, storedModel)
	storedTier, err := resolveServiceTier(conv.CurrentServiceTier, serviceTier, tiers)
	if err != nil {
		return VisitModelChoice{}, err
	}
	if err := db.Model(&models.ReactConversation{}).Where("id = ?", conv.ID).Updates(map[string]any{
		"current_configuration_id": storedConfig,
		"current_model_id":         storedModel,
		"current_model_set":        true,
		"current_reasoning_effort": storedEffort,
		"current_service_tier":     storedTier,
		"model_notice":             "",
	}).Error; err != nil {
		return VisitModelChoice{}, err
	}
	conv.CurrentConfigurationID = storedConfig
	conv.CurrentModelID = storedModel
	conv.CurrentModelSet = true
	conv.CurrentReasoningEffort = storedEffort
	conv.CurrentServiceTier = storedTier
	var noNotice apperr.Code
	conv.ModelNotice = noNotice
	return visitModelChoice(conv, backend, tiers), nil
}

func loadVisitConversation(db *gorm.DB, runID, nodeID string, iteration int) (models.ReactConversation, error) {
	if iteration < 1 {
		iteration = 1
	}
	var conv models.ReactConversation
	err := db.Where("run_id = ? AND node_id = ? AND iteration = ?", runID, nodeID, iteration).Order("id desc").First(&conv).Error
	if err != nil {
		return models.ReactConversation{}, soloErr(http.StatusNotFound, apperr.VisitNotStarted, "visit has no conversation yet")
	}
	return conv, nil
}

// AcceptVisitSelection checks a choice against the Agent's bound groups.
// The primary model is stored as empty. The Agent row is not modified.
func AcceptVisitSelection(db *gorm.DB, agent Agent, configurationID, modelID, effort string) (storedConfig, storedModel, storedEffort string, backend models.AcpBackend, err error) {
	return acceptVisitSelection(db, agent, configurationID, modelID, effort)
}

// acceptVisitSelection checks a choice against the Agent's bound groups.
// The primary model is stored as empty. The Agent row is not modified.
func acceptVisitSelection(db *gorm.DB, agent Agent, configurationID, modelID, effort string) (storedConfig, storedModel, storedEffort string, backend models.AcpBackend, err error) {
	selected, err := selectSoloConfiguration(db, agent, configurationID)
	if err != nil {
		return "", "", "", models.AcpBackendUnset, err
	}
	if selected.ModelBinding == nil {
		return "", "", "", models.AcpBackendUnset, modelNotInConfiguration()
	}
	configuration, err := NewModelConfigurationService(db).Get(selected.ModelBinding.ConfigurationID)
	if err != nil || configuration.State != string(models.ModelRoutingStateActive) || configuration.Backend != strings.TrimSpace(string(selected.AcpBackend)) {
		return "", "", "", models.AcpBackendUnset, configurationUnavailable()
	}
	modelID = strings.TrimSpace(modelID)
	if modelID != "" && !modelrouting.AcceptsConfiguredModel(configuration.Binding, modelID) {
		return "", "", "", models.AcpBackendUnset, modelNotInConfiguration()
	}
	if modelID != "" && configuration.Binding.Kind == string(models.ModelBindingConnection) {
		connection, connErr := NewModelConnectionService(db).Get(configuration.Binding.ConnectionID)
		if connErr != nil || connection.State != string(models.ModelRoutingStateActive) || !modelrouting.ModelInCatalog(connection, modelID) {
			return "", "", "", models.AcpBackendUnset, modelUnavailable()
		}
	}
	if modelID == strings.TrimSpace(configuration.Binding.ModelID) {
		modelID = ""
	}
	effort = strings.TrimSpace(effort)
	if err := acceptVisitEffort(db, configuration, modelID, effort); err != nil {
		return "", "", "", models.AcpBackendUnset, err
	}
	return configuration.ID, modelID, effort, models.AcpBackend(configuration.Backend), nil
}

func acceptVisitEffort(db *gorm.DB, configuration modelrouting.Configuration, modelID, effort string) error {
	if effort == "" {
		return nil
	}
	id := modelID
	if id == "" {
		id = strings.TrimSpace(configuration.Binding.ModelID)
	}
	var connection *modelrouting.Connection
	if configuration.Binding.Kind == string(models.ModelBindingConnection) {
		loaded, err := NewModelConnectionService(db).Get(configuration.Binding.ConnectionID)
		if err != nil || loaded.State != string(models.ModelRoutingStateActive) {
			return reasoningEffortUnavailable()
		}
		connection = &loaded
	}
	for _, choice := range modelrouting.ReasoningEfforts(configuration.Backend, id, connection) {
		if choice == effort {
			return nil
		}
	}
	return reasoningEffortUnavailable()
}
