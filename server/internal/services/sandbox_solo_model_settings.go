package services

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	"github.com/cocofhu/grasp/internal/sandboxops"
	"github.com/cocofhu/grasp/internal/visitmodel"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/chatsession"
	"github.com/cocofhu/grasp/internal/modelconfig"
	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"

	"github.com/rs/zerolog/log"
)

// soloModelAligner applies model, effort and speed tier to the sandbox
// default chat in one switch. A restart that did not resume the native
// conversation means the next prompt must carry the prior dialogue.
type soloModelAligner interface {
	AlignChatSettings(ctx context.Context, sandboxID uint, model, effort, tier string) (sandboxops.ChatSwitch, error)
}

func (s *SoloService) modelAligner() soloModelAligner {
	if s.modelAlign != nil {
		return s.modelAlign
	}
	if s.sbx != nil {
		return s.sbx
	}
	return nil
}

// SetCurrentModelSettings stores the model later turns will use. Empty means
// the primary model. The Agent configuration is not written. A turn that is
// already generating keeps its model; the sandbox is updated before the next
// turn starts. Omitted settings are preserved and validated before any write;
// an effort-only request never changes the selected model.
func (s *SoloService) SetCurrentModelSettings(ctx context.Context, id, user string, requested, requestedEffort, requestedServiceTier *string) (*SoloSessionView, error) {
	return s.SetCurrentModelRouteSettings(ctx, id, user, nil, requested, requestedEffort, requestedServiceTier)
}

// SetCurrentModelRouteSettings stores a group-qualified choice without interrupting
// the active turn. Omitted group keeps the current group; empty selects the default.
// An omitted speed tier is kept while the selected model still offers it.
func (s *SoloService) SetCurrentModelRouteSettings(ctx context.Context, id, user string, requestedConfiguration, requested, requestedEffort, requestedServiceTier *string) (*SoloSessionView, error) {
	row, err := s.Require(id, user)
	if err != nil {
		return nil, err
	}
	if row.Status == models.SoloStatusClosed {
		return nil, sessionClosed()
	}
	if row.Status == models.SoloStatusError {
		return nil, soloErr(http.StatusConflict, apperr.SessionError, "sandbox is unavailable; restart the session")
	}
	if s.agents == nil {
		return nil, errors.New("solo unavailable")
	}
	agent, ok := s.agents.Get(row.AgentName)
	if !ok {
		return nil, agentNotFound(row.AgentName)
	}
	if s.sbx != nil {
		agent = s.sbx.EffectiveAgent(agent)
	}
	configurationID := chatConfigurationID(row)
	if requestedConfiguration != nil {
		configurationID = *requestedConfiguration
	}
	agent, err = visitmodel.SelectConfiguration(s.db, agent, configurationID)
	if err != nil {
		return nil, err
	}
	configurationID = agent.ModelBinding.ConfigurationID
	model := chatModelID(row)
	if requested != nil {
		model = *requested
	} else if requestedConfiguration != nil && configurationID != chatConfigurationID(row) {
		model = ""
	}
	stored, err := s.acceptInitialModel(agent, model)
	if err != nil {
		return nil, err
	}
	effort := strings.TrimSpace(row.CurrentReasoningEffort)
	if pinned, locked := s.lockedEffort(agent, stored); locked {
		if requestedEffort != nil {
			asked := strings.TrimSpace(*requestedEffort)
			if asked != "" && asked != pinned {
				return nil, s.validateReasoningEffort(agent, stored, asked)
			}
		}
		effort = pinned
	} else if requestedEffort != nil {
		effort = strings.TrimSpace(*requestedEffort)
		if err := s.validateSessionReasoningEffort(ctx, row, agent, stored, effort); err != nil {
			return nil, err
		}
	} else if s.validateSessionReasoningEffort(ctx, row, agent, stored, effort) != nil {
		effort = ""
	}
	serviceTier, err := visitmodel.ResolveServiceTier(row.CurrentServiceTier, requestedServiceTier, s.serviceTiers(agent, stored))
	if err != nil {
		return nil, err
	}
	if err := s.db.Model(&models.SoloSession{}).Where("id = ?", row.ID).Updates(map[string]any{
		"current_configuration_id": configurationID, "current_model_id": stored, "current_model_set": true, "current_reasoning_effort": effort, "current_service_tier": serviceTier, "model_notice": "",
	}).Error; err != nil {
		return nil, err
	}
	c := s.lookup(row.ID)
	if c == nil {
		return s.Get(ctx, row.ID, user)
	}
	c.settingsMu.Lock()
	defer c.settingsMu.Unlock()
	view, err := s.Get(ctx, row.ID, user)
	if err != nil {
		return nil, err
	}
	// This only announces the next-turn selection. The active CLI and its
	// applied route stay untouched until alignSessionModel runs at a boundary.
	pendingChange := ""
	if chatConfigurationID(&view.SoloSession) != appliedChatConfigurationID(&view.SoloSession) || chatModelID(&view.SoloSession) != appliedChatModelID(&view.SoloSession) {
		pendingChange = "model"
	} else if view.CurrentReasoningEffort != view.AppliedReasoningEffort {
		pendingChange = "effort"
	} else if view.CurrentServiceTier != view.AppliedServiceTier {
		pendingChange = "serviceTier"
	}
	c.stream.Session(string(SoloEventModel), map[string]any{
		"currentConfigurationId": view.CurrentConfigurationID, "currentModelId": view.CurrentModelID, "currentModelSet": view.CurrentModelSet,
		"reasoningEffort": view.CurrentReasoningEffort, "reasoningEfforts": view.ReasoningEfforts,
		"serviceTier": view.CurrentServiceTier, "serviceTiers": view.ServiceTiers,
		"backend": string(view.Backend), "modelNotice": string(view.ModelNotice), "pendingChange": pendingChange,
	}, chatsession.KeepNone)
	return view, nil
}

func (s *SoloService) reasoningEfforts(agent agentapi.Agent, requestedModel string) []string {
	if agent.ModelBinding == nil || agent.ModelBinding.Kind != modelrouting.BindingConfiguration {
		return nil
	}
	configuration, err := modelconfig.NewConfigurations(s.db).Get(agent.ModelBinding.ConfigurationID)
	if err != nil || configuration.State != modelrouting.RoutingActive || configuration.Backend != modelrouting.Backend(strings.TrimSpace(string(agent.AcpBackend))) {
		return nil
	}
	id := strings.TrimSpace(requestedModel)
	if id == "" {
		id = strings.TrimSpace(configuration.Binding.ModelID)
	}
	if !modelrouting.AcceptsConfiguredModel(configuration.Binding, id) {
		return nil
	}
	var connection *modelrouting.Connection
	if configuration.Binding.Kind == modelrouting.BindingConnection {
		value, err := modelconfig.NewConnections(s.db).Get(configuration.Binding.ConnectionID)
		if err != nil || value.State != modelrouting.RoutingActive {
			return nil
		}
		connection = &value
	}
	efforts := modelrouting.ReasoningEfforts(string(configuration.Backend), id, connection)
	if configuration.Backend == modelrouting.BackendOpenCode {
		efforts = modelrouting.SessionEffortChoices(efforts, configuration.Binding.ToolSettings.ModelEfforts[id])
	}
	return efforts
}

// lockedEffort is a custom token saved for this model. It is not a chat menu
// entry: the session keeps it and cannot pick another level.
func (s *SoloService) lockedEffort(agent agentapi.Agent, model string) (string, bool) {
	pinned := s.configuredOpenCodeEffort(agent, model)
	if pinned == "" {
		return "", false
	}
	for _, option := range s.reasoningEfforts(agent, model) {
		if option == pinned {
			return "", false
		}
	}
	return pinned, true
}

// configuredOpenCodeEffort is the variant saved on the model group. An empty
// result means the run uses OpenCode's default. A session can still change the
// variant afterwards without writing it back here.
func (s *SoloService) configuredOpenCodeEffort(agent agentapi.Agent, model string) string {
	if agent.ModelBinding == nil || agent.ModelBinding.Kind != modelrouting.BindingConfiguration || strings.TrimSpace(string(agent.AcpBackend)) != string(modelrouting.BackendOpenCode) {
		return ""
	}
	configuration, err := modelconfig.NewConfigurations(s.db).Get(agent.ModelBinding.ConfigurationID)
	if err != nil || configuration.State != modelrouting.RoutingActive || configuration.Backend != modelrouting.BackendOpenCode {
		return ""
	}
	id := strings.TrimSpace(model)
	if id == "" {
		id = strings.TrimSpace(configuration.Binding.ModelID)
	}
	if !modelrouting.AcceptsConfiguredModel(configuration.Binding, id) {
		return ""
	}
	effort := strings.TrimSpace(configuration.Binding.ToolSettings.ModelEfforts[id])
	if !modelrouting.ValidEffortToken(effort) {
		return ""
	}
	return effort
}

func (s *SoloService) validateReasoningEffort(agent agentapi.Agent, model, effort string) error {
	if effort == "" {
		return nil
	}
	if pinned := s.configuredOpenCodeEffort(agent, model); pinned != "" && effort == pinned {
		return nil
	}
	for _, option := range s.reasoningEfforts(agent, model) {
		if option == effort {
			return nil
		}
	}
	return reasoningEffortUnavailable()
}

// liveReasoningEfforts uses a running DSH session's negotiated ACP choices only
// for that exact current model. It never assigns those choices to another model
// or writes them into the shared model catalog.
func (s *SoloService) liveReasoningEfforts(ctx context.Context, row *models.SoloSession, agent agentapi.Agent, model string) []string {
	if s.sbx == nil || row.SandboxID == 0 || row.Status != models.SoloStatusRunning || agent.AcpBackend != modelrouting.BackendDeepSeekHarness || agent.ModelBinding == nil || chatConfigurationID(row) != appliedChatConfigurationID(row) || agent.ModelBinding.ConfigurationID != appliedChatConfigurationID(row) {
		return nil
	}
	configuration, err := modelconfig.NewConfigurations(s.db).Get(agent.ModelBinding.ConfigurationID)
	if err != nil || configuration.State != modelrouting.RoutingActive || configuration.Backend != agent.AcpBackend {
		return nil
	}
	id := strings.TrimSpace(model)
	if id == "" {
		id = strings.TrimSpace(configuration.Binding.ModelID)
	}
	if !modelrouting.AcceptsConfiguredModel(configuration.Binding, id) {
		return nil
	}
	if configuration.Binding.Kind == modelrouting.BindingConnection {
		connection, err := modelconfig.NewConnections(s.db).Get(configuration.Binding.ConnectionID)
		if err != nil || connection.State != modelrouting.RoutingActive {
			return nil
		}
		found := false
		for _, candidate := range connection.Models {
			if candidate.ID == id {
				found = true
				if candidate.Capabilities.Reasoning != nil && !*candidate.Capabilities.Reasoning {
					return nil
				}
			}
		}
		if !found {
			return nil
		}
	}
	state, err := s.sbx.ChatModelSettings(ctx, row.SandboxID)
	if err != nil {
		return nil
	}
	selected, err := s.acceptInitialModel(agent, state.Selected)
	if err != nil {
		return nil
	}
	wanted, err := s.acceptInitialModel(agent, model)
	if err != nil || selected != wanted {
		return nil
	}
	if state.ReasoningEfforts == nil {
		return nil
	}
	return append([]string{}, state.ReasoningEfforts...)
}

func (s *SoloService) validateSessionReasoningEffort(ctx context.Context, row *models.SoloSession, agent agentapi.Agent, model, effort string) error {
	if effort == "" {
		return nil
	}
	if choices := s.liveReasoningEfforts(ctx, row, agent, model); choices != nil {
		for _, choice := range choices {
			if choice == effort {
				return nil
			}
		}
		return reasoningEffortUnavailable()
	}
	return s.validateReasoningEffort(agent, model, effort)
}

func (s *SoloService) rememberAppliedRoute(id, configuration, model, effort, tier string) error {
	return s.db.Model(&models.SoloSession{}).Where("id = ?", id).Updates(map[string]any{
		"applied_configuration_id": configuration, "applied_model_id": model, "applied_model_set": true, "applied_reasoning_effort": effort, "applied_service_tier": strings.TrimSpace(tier), "model_notice": "",
	}).Error
}

// alignSessionModel pushes the session's current model to the sandbox when it
// differs from the model already applied. Failure restores the previous model
// and reports it to the open page. The in-flight turn is left alone; this runs
// only at the start of a turn.
func (s *SoloService) alignSessionModel(ctx context.Context, c *soloChat, sandboxID uint, row *models.SoloSession) (bool, error) {
	desired, applied := chatModelID(row), appliedChatModelID(row)
	desiredConfiguration, appliedConfiguration := chatConfigurationID(row), appliedChatConfigurationID(row)
	defaultConfiguration := s.defaultConfigurationID(row.AgentName)
	if desiredConfiguration == "" {
		desiredConfiguration = defaultConfiguration
	}
	if appliedConfiguration == "" {
		appliedConfiguration = defaultConfiguration
	}
	storedEffort := strings.TrimSpace(row.CurrentReasoningEffort)
	desiredEffort := s.resolveChatEffort(ctx, row, desired, storedEffort)
	appliedEffort := strings.TrimSpace(row.AppliedReasoningEffort)
	desiredTier, appliedTier := row.CurrentServiceTier, row.AppliedServiceTier
	var changed, resumed bool
	var err error
	if s.sbx != nil && s.modelAlign == nil {
		var agent agentapi.Agent
		agent, err = s.sessionAgent(row)
		if err != nil {
			return false, err
		}
		changed, err = s.sbx.AlignSoloModelRoute(ctx, sandboxID, agent)
	}
	routeChanged := changed
	if err == nil && !changed && !row.ModelContextPending && desired == applied && desiredEffort == appliedEffort && desiredTier == appliedTier && desiredConfiguration == appliedConfiguration {
		if err := s.persistResolvedEffort(row, storedEffort, desiredEffort); err != nil {
			return false, err
		}
		return false, nil
	}
	if err == nil {
		aligner := s.modelAligner()
		if aligner == nil {
			return changed, nil
		}
		// Mark before the mutation: the bridge may restart its CLI and then lose
		// the response. A retry must still supply the task's existing context.
		if err := s.db.Model(&models.SoloSession{}).Where("id = ?", row.ID).Update("model_context_pending", true).Error; err != nil {
			return false, err
		}
		var sw sandboxops.ChatSwitch
		sw, err = aligner.AlignChatSettings(ctx, sandboxID, desired, desiredEffort, desiredTier)
		changed = changed || sw.Restarted
		resumed = sw.Resumed
	}
	if err != nil {
		if ctx.Err() != nil || errors.Is(err, sandboxops.ErrChatModelUnknown) {
			return false, err
		}
		if routeChanged && s.sbx != nil {
			previous := *row
			previous.CurrentConfigurationID = appliedConfiguration
			previous.CurrentModelID, previous.CurrentModelSet = applied, true
			previous.CurrentReasoningEffort, previous.CurrentServiceTier = appliedEffort, appliedTier
			oldAgent, rollbackErr := s.sessionAgent(&previous)
			if rollbackErr == nil {
				_, rollbackErr = s.sbx.AlignSoloModelSelection(ctx, sandboxID, oldAgent, soloRouteSelection(&previous))
			}
			if rollbackErr != nil {
				return false, prompts.NewError(prompts.StatusModelRollbackFailed, prompts.Args{"Detail": errors.Join(err, rollbackErr)})
			}
		}
		res := s.db.Model(&models.SoloSession{}).Where("id = ? AND current_model_id = ? AND current_model_set = ? AND COALESCE(current_reasoning_effort, '') = ? AND COALESCE(current_configuration_id, '') = ? AND COALESCE(current_service_tier, '') = ?", row.ID, row.CurrentModelID, row.CurrentModelSet, row.CurrentReasoningEffort, row.CurrentConfigurationID, row.CurrentServiceTier).Updates(map[string]any{
			"current_configuration_id": appliedConfiguration, "current_model_id": applied, "current_model_set": true, "current_reasoning_effort": appliedEffort, "current_service_tier": appliedTier, "model_notice": apperr.ModelSwitchFailed,
		})
		if res.Error == nil && res.RowsAffected > 0 {
			c.stream.Session(string(SoloEventModel), map[string]any{
				"currentConfigurationId": appliedConfiguration, "currentModelId": applied, "currentModelSet": true, "reasoningEffort": appliedEffort,
				"serviceTier":  appliedTier,
				"serviceTiers": visitmodel.ConfiguredServiceTiers(s.db, appliedConfiguration, applied),
				"modelNotice":  string(apperr.ModelSwitchFailed), "error": "model switch failed; previous settings were restored",
			}, chatsession.KeepNone)
		}
		log.Warn().Err(err).Str("session", row.ID).Str("configuration", desiredConfiguration).Str("model", desired).Msg("solo model switch rolled back")
		return false, err
	}
	// The coding agent carried its native conversation into the new settings,
	// so there is nothing to replay. A route change replaced the whole runtime,
	// and a switch still pending from an earlier turn left the resumed
	// conversation without the dialogue; both still replay it.
	if resumed && !routeChanged && !row.ModelContextPending {
		if err := s.db.Model(&models.SoloSession{}).Where("id = ?", row.ID).Update("model_context_pending", false).Error; err != nil {
			return false, err
		}
		if err := s.persistResolvedEffort(row, storedEffort, desiredEffort); err != nil {
			return false, err
		}
		return false, s.rememberAppliedRoute(row.ID, desiredConfiguration, desired, desiredEffort, desiredTier)
	}
	changed = changed || row.ModelContextPending || desired != applied || desiredEffort != appliedEffort || desiredTier != appliedTier || desiredConfiguration != appliedConfiguration
	if changed {
		if err := s.db.Model(&models.SoloSession{}).Where("id = ?", row.ID).Update("model_context_pending", true).Error; err != nil {
			return false, err
		}
	}
	if err := s.persistResolvedEffort(row, storedEffort, desiredEffort); err != nil {
		return false, err
	}
	if err := s.rememberAppliedRoute(row.ID, desiredConfiguration, desired, desiredEffort, desiredTier); err != nil {
		return false, err
	}
	return changed, nil
}

// resolveChatEffort keeps a saved level and otherwise takes the tool's own
// default for the model, then max, falling back to the last advertised
// choice. Models without a list stay empty.
func (s *SoloService) resolveChatEffort(ctx context.Context, row *models.SoloSession, model, effort string) string {
	effort = strings.TrimSpace(effort)
	if effort != "" || row == nil {
		return effort
	}
	agent, err := s.sessionAgent(row)
	if err != nil {
		return ""
	}
	choices := s.liveReasoningEfforts(ctx, row, agent, model)
	if choices == nil {
		choices = s.reasoningEfforts(agent, model)
	}
	if len(choices) == 0 {
		return ""
	}
	if def := s.toolDefaultEffort(agent, model); slices.Contains(choices, def) {
		return def
	}
	if slices.Contains(choices, "max") {
		return "max"
	}
	return choices[len(choices)-1]
}

// toolDefaultEffort is the level a platform tool runs the model at when its
// catalog says; empty otherwise.
func (s *SoloService) toolDefaultEffort(agent agentapi.Agent, requestedModel string) string {
	if agent.ModelBinding == nil || agent.ModelBinding.Kind != modelrouting.BindingConfiguration {
		return ""
	}
	configuration, err := modelconfig.NewConfigurations(s.db).Get(agent.ModelBinding.ConfigurationID)
	if err != nil || configuration.Binding.Kind != modelrouting.BindingPlatform {
		return ""
	}
	id := strings.TrimSpace(requestedModel)
	if id == "" {
		id = strings.TrimSpace(configuration.Binding.ModelID)
	}
	return modelrouting.DefaultReasoningEffort(string(configuration.Backend), id)
}

func (s *SoloService) persistResolvedEffort(row *models.SoloSession, stored, resolved string) error {
	if row == nil || resolved == stored {
		return nil
	}
	res := s.db.Model(&models.SoloSession{}).Where("id = ? AND COALESCE(current_reasoning_effort, '') = ?", row.ID, stored).Update("current_reasoning_effort", resolved)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected > 0 {
		row.CurrentReasoningEffort = resolved
	}
	return nil
}

func soloRouteSelection(row *models.SoloSession) sandboxapi.RouteSelection {
	return sandboxapi.RouteSelection{
		ConfigurationID: chatConfigurationID(row), ModelID: chatModelID(row),
		ReasoningEffort: row.CurrentReasoningEffort, ServiceTier: row.CurrentServiceTier,
	}
}
