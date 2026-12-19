package session

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/chatsession"
	"github.com/cocofhu/grasp/internal/clicatalog"
	conversationapi "github.com/cocofhu/grasp/internal/conversation/api"
	modelapi "github.com/cocofhu/grasp/internal/modelconfig/api"
	modelcatalog "github.com/cocofhu/grasp/internal/modelconfig/api/catalog"
	"github.com/cocofhu/grasp/internal/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/internal/modelconfig/api/toolpolicy"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/modelselection"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

// SetCurrentModelSettings stores the model later turns will use. Empty means
// the primary model. The Agent configuration is not written. A turn that is
// already generating keeps its model; the sandbox is updated before the next
// turn starts. Omitted settings are preserved and validated before any write;
// an effort-only request never changes the selected model.
func (s *ConversationService) SetCurrentModelSettings(ctx context.Context, id, user string, requested, requestedEffort, requestedServiceTier *string) (*ConversationView, error) {
	return s.SetCurrentModelRouteSettings(ctx, id, user, nil, requested, requestedEffort, requestedServiceTier)
}

// SetCurrentModelRouteSettings stores a group-qualified choice without interrupting
// the active turn. Omitted group keeps the current group; empty selects the default.
// An omitted speed tier is kept while the selected model still offers it.
func (s *ConversationService) SetCurrentModelRouteSettings(ctx context.Context, id, user string, requestedConfiguration, requested, requestedEffort, requestedServiceTier *string) (*ConversationView, error) {
	row, err := s.requireWritable(id, user)
	if err != nil {
		return nil, err
	}
	if row.Status == models.ConversationStatusClosed {
		return nil, sessionClosed()
	}
	if row.Status == models.ConversationStatusError {
		return nil, conversationErr(http.StatusConflict, apperr.SessionError, "sandbox is unavailable; restart the session")
	}
	if s.agents == nil {
		return nil, errors.New("conversation unavailable")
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
	agent, err = modelselection.SelectConfiguration(s.db, agent, configurationID)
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
	effort, err := s.resolveSessionEffort(ctx, row, agent, stored, requestedEffort)
	if err != nil {
		return nil, err
	}
	serviceTier, err := modelapi.ResolveServiceTier(row.CurrentServiceTier, requestedServiceTier, s.serviceTiers(agent, stored))
	if err != nil {
		return nil, err
	}
	if err := s.SaveCurrentModelSelection(row.ID, configurationID, stored, effort, serviceTier); err != nil {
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
	if chatConfigurationID(&view.Session) != appliedChatConfigurationID(&view.Session) || chatModelID(&view.Session) != appliedChatModelID(&view.Session) {
		pendingChange = "model"
	} else if view.CurrentReasoningEffort != view.AppliedReasoningEffort {
		pendingChange = "effort"
	} else if view.CurrentServiceTier != view.AppliedServiceTier {
		pendingChange = "serviceTier"
	}
	c.stream.Session(string(ConversationEventModel), map[string]any{
		"currentConfigurationId": view.CurrentConfigurationID, "currentModelId": view.CurrentModelID,
		"reasoningEffort": view.CurrentReasoningEffort, "reasoningEfforts": view.ReasoningEfforts,
		"serviceTier": view.CurrentServiceTier, "serviceTiers": view.ServiceTiers,
		"backend": string(view.Backend), "modelNotice": string(view.ModelNotice), "pendingChange": pendingChange,
	}, chatsession.KeepNone)
	return view, nil
}

func (s *ConversationService) resolveSessionEffort(ctx context.Context, row *conversationapi.Session, agent agentapi.Agent, stored string, requestedEffort *string) (string, error) {
	effort := strings.TrimSpace(row.CurrentReasoningEffort)
	if pinned, locked := s.lockedEffort(agent, stored); locked {
		if requestedEffort != nil {
			asked := strings.TrimSpace(*requestedEffort)
			if asked != "" && asked != pinned {
				return "", s.validateReasoningEffort(agent, stored, asked)
			}
		}
		effort = pinned
	} else if requestedEffort != nil {
		effort = strings.TrimSpace(*requestedEffort)
		if err := s.validateSessionReasoningEffort(ctx, row, agent, stored, effort); err != nil {
			return "", err
		}
	} else if s.validateSessionReasoningEffort(ctx, row, agent, stored, effort) != nil {
		effort = ""
	}
	return effort, nil
}

func (s *ConversationService) reasoningEfforts(agent agentapi.Agent, requestedModel string) []string {
	if agent.ModelBinding == nil || agent.ModelBinding.Kind != modelrouting.BindingConfiguration {
		return nil
	}
	configuration, err := modelcatalog.NewConfigurations(s.db).Get(agent.ModelBinding.ConfigurationID)
	if err != nil || configuration.State != modelrouting.RoutingActive || configuration.Backend != clicatalog.Backend(strings.TrimSpace(string(agent.AcpBackend))) {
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
		value, err := modelcatalog.NewConnections(s.db).Get(configuration.Binding.ConnectionID)
		if err != nil || value.State != modelrouting.RoutingActive {
			return nil
		}
		connection = &value
	}
	efforts := toolpolicy.ReasoningEfforts(string(configuration.Backend), id, connection)
	if configuration.Backend == clicatalog.BackendOpenCode {
		efforts = toolpolicy.SessionEffortChoices(efforts, configuration.Binding.ToolSettings.ModelEfforts[id])
	}
	return efforts
}

// lockedEffort is a custom token saved for this model. It is not a chat menu
// entry: the session keeps it and cannot pick another level.
func (s *ConversationService) lockedEffort(agent agentapi.Agent, model string) (string, bool) {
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
// result means the session uses OpenCode's default. A session can still change the
// variant afterwards without writing it back here.
func (s *ConversationService) configuredOpenCodeEffort(agent agentapi.Agent, model string) string {
	if agent.ModelBinding == nil || agent.ModelBinding.Kind != modelrouting.BindingConfiguration || strings.TrimSpace(string(agent.AcpBackend)) != string(clicatalog.BackendOpenCode) {
		return ""
	}
	configuration, err := modelcatalog.NewConfigurations(s.db).Get(agent.ModelBinding.ConfigurationID)
	if err != nil || configuration.State != modelrouting.RoutingActive || configuration.Backend != clicatalog.BackendOpenCode {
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
	if !toolpolicy.ValidEffortToken(effort) {
		return ""
	}
	return effort
}

func (s *ConversationService) validateReasoningEffort(agent agentapi.Agent, model, effort string) error {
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
func (s *ConversationService) liveReasoningEfforts(ctx context.Context, row *conversationapi.Session, agent agentapi.Agent, model string) []string {
	if s.sbx == nil || row.SandboxID == 0 || row.Status != models.ConversationStatusRunning || agent.AcpBackend != clicatalog.BackendDeepSeekHarness || agent.ModelBinding == nil || chatConfigurationID(row) != appliedChatConfigurationID(row) || agent.ModelBinding.ConfigurationID != appliedChatConfigurationID(row) {
		return nil
	}
	configuration, err := modelcatalog.NewConfigurations(s.db).Get(agent.ModelBinding.ConfigurationID)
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
		connection, err := modelcatalog.NewConnections(s.db).Get(configuration.Binding.ConnectionID)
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
	state, err := s.sbx.ChatModelSettings(sandbox.WithChatID(ctx, row.ChatID), row.SandboxID)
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

func (s *ConversationService) validateSessionReasoningEffort(ctx context.Context, row *conversationapi.Session, agent agentapi.Agent, model, effort string) error {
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

func (s *ConversationService) resolveChatEffort(ctx context.Context, row *conversationapi.Session, model, effort string) string {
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
func (s *ConversationService) toolDefaultEffort(agent agentapi.Agent, requestedModel string) string {
	if agent.ModelBinding == nil || agent.ModelBinding.Kind != modelrouting.BindingConfiguration {
		return ""
	}
	configuration, err := modelcatalog.NewConfigurations(s.db).Get(agent.ModelBinding.ConfigurationID)
	if err != nil || configuration.Binding.Kind != modelrouting.BindingPlatform {
		return ""
	}
	id := strings.TrimSpace(requestedModel)
	if id == "" {
		id = strings.TrimSpace(configuration.Binding.ModelID)
	}
	return toolpolicy.DefaultReasoningEffort(string(configuration.Backend), id)
}
