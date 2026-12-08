package services

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/cocofhu/grasp/internal/agentcatalog"
	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/modelconfig"
	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/cocofhu/grasp/internal/models"
	"gorm.io/gorm"
)

// selectSoloConfiguration selects an effective Agent's bound group or, when
// enabled, any active saved group. It only constructs the execution view;
// the saved Agent is untouched.
func selectSoloConfiguration(db *gorm.DB, agent agentapi.Agent, configurationID string) (agentapi.Agent, error) {
	if err := modelrouting.ValidateConfigurationReference(agent.ModelBinding); err != nil {
		return agentapi.Agent{}, soloWrap(err, http.StatusBadRequest, apperr.AgentModelConfigurationInvalid, err.Error(), nil)
	}
	id := strings.TrimSpace(configurationID)
	if id == "" {
		id = agent.ModelBinding.ConfigurationID
	}
	if !modelrouting.HasConfiguration(agent.ModelBinding, id) {
		return agentapi.Agent{}, soloErr(http.StatusBadRequest, apperr.ConfigurationNotBound, "model group is not bound to the agent")
	}
	configuration, err := modelconfig.NewConfigurations(db).Get(id)
	if err != nil || configuration.State != modelrouting.RoutingActive {
		return agentapi.Agent{}, configurationUnavailable()
	}
	if _, err := agentcatalog.ParseAcpBackend(string(configuration.Backend)); err != nil {
		return agentapi.Agent{}, fmt.Errorf("selected model group: %w", err)
	}
	previousBackend := agent.AcpBackend
	agent.AcpBackend = configuration.Backend
	agent.ModelBinding = modelrouting.ConfigurationReference(id)
	if agent.Layout.ConfigRoot == "" || agent.Layout.ConfigRoot == agentcatalog.DefaultConfigRootForBackend(previousBackend) {
		agent.Layout.ConfigRoot = agentcatalog.DefaultConfigRootForBackend(agent.AcpBackend)
	}
	return agent, nil
}

func chatConfigurationID(row *models.SoloSession) string {
	if row.CurrentModelSet {
		return strings.TrimSpace(row.CurrentConfigurationID)
	}
	return strings.TrimSpace(row.InitialConfigurationID)
}

func appliedChatConfigurationID(row *models.SoloSession) string {
	if row.AppliedModelSet {
		return strings.TrimSpace(row.AppliedConfigurationID)
	}
	return strings.TrimSpace(row.InitialConfigurationID)
}

// chatModelID is the model the next turn should use. An old row that never
// stored a current model still follows its opening model.
func chatModelID(row *models.SoloSession) string {
	if row == nil {
		return ""
	}
	if row.CurrentModelSet {
		return strings.TrimSpace(row.CurrentModelID)
	}
	return strings.TrimSpace(row.InitialModelID)
}

// appliedChatModelID is the model the sandbox chat was last given.
func appliedChatModelID(row *models.SoloSession) string {
	if row == nil {
		return ""
	}
	return modelrouting.AppliedOrInitialModelID(row.AppliedModelSet, row.AppliedModelID, row.InitialModelID)
}
