package selection

import (
	"context"
	"slices"
	"strings"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/clicatalog"
	conversationapi "github.com/cocofhu/grasp/internal/conversation/api"
	"github.com/cocofhu/grasp/internal/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/internal/modelconfig/api/toolpolicy"
	"github.com/cocofhu/grasp/internal/models"
)

func (s *Resolver) resolveSessionEffort(ctx context.Context, row *conversationapi.Session, agent agentapi.Agent, stored string, requestedEffort *string) (string, error) {
	effort := strings.TrimSpace(row.CurrentReasoningEffort)
	if pinned, locked := s.LockedEffort(agent, stored); locked {
		if requestedEffort != nil {
			asked := strings.TrimSpace(*requestedEffort)
			if asked != "" && asked != pinned {
				return "", s.ValidateEffort(agent, stored, asked)
			}
		}
		effort = pinned
	} else if requestedEffort != nil {
		effort = strings.TrimSpace(*requestedEffort)
		if err := s.ValidateSessionEffort(ctx, row, agent, stored, effort); err != nil {
			return "", err
		}
	} else if s.ValidateSessionEffort(ctx, row, agent, stored, effort) != nil {
		effort = ""
	}
	return effort, nil
}

func (s *Resolver) ReasoningEfforts(agent agentapi.Agent, requestedModel string) []string {
	if agent.ModelBinding == nil || agent.ModelBinding.Kind != modelrouting.BindingConfiguration {
		return nil
	}
	configuration, err := s.Catalog.Configuration(agent.ModelBinding.ConfigurationID)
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
		value, err := s.Catalog.Connection(configuration.Binding.ConnectionID)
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

// LockedEffort is a custom token saved for this model. It is not a chat menu
// entry: the session keeps it and cannot pick another level.
func (s *Resolver) LockedEffort(agent agentapi.Agent, model string) (string, bool) {
	pinned := s.ConfiguredOpenCodeEffort(agent, model)
	if pinned == "" {
		return "", false
	}
	for _, option := range s.ReasoningEfforts(agent, model) {
		if option == pinned {
			return "", false
		}
	}
	return pinned, true
}

// ConfiguredOpenCodeEffort is the variant saved on the model group. An empty
// result means the session uses OpenCode's default. A session can still change the
// variant afterwards without writing it back here.
func (s *Resolver) ConfiguredOpenCodeEffort(agent agentapi.Agent, model string) string {
	if agent.ModelBinding == nil || agent.ModelBinding.Kind != modelrouting.BindingConfiguration || strings.TrimSpace(string(agent.AcpBackend)) != string(clicatalog.BackendOpenCode) {
		return ""
	}
	configuration, err := s.Catalog.Configuration(agent.ModelBinding.ConfigurationID)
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

func (s *Resolver) ValidateEffort(agent agentapi.Agent, model, effort string) error {
	if effort == "" {
		return nil
	}
	if pinned := s.ConfiguredOpenCodeEffort(agent, model); pinned != "" && effort == pinned {
		return nil
	}
	for _, option := range s.ReasoningEfforts(agent, model) {
		if option == effort {
			return nil
		}
	}
	return apperr.NewReasoningEffortUnavailable()
}

// LiveReasoningEfforts uses a running DSH session's negotiated ACP choices only
// for that exact current model. It never assigns those choices to another model
// or writes them into the shared model catalog.
func (s *Resolver) LiveReasoningEfforts(ctx context.Context, row *conversationapi.Session, agent agentapi.Agent, model string) []string {
	if s.Live == nil || row.SandboxID == 0 || row.Status != models.ConversationStatusRunning || agent.AcpBackend != clicatalog.BackendDeepSeekHarness || agent.ModelBinding == nil || ConfigurationID(row) != AppliedConfigurationID(row) || agent.ModelBinding.ConfigurationID != AppliedConfigurationID(row) {
		return nil
	}
	configuration, err := s.Catalog.Configuration(agent.ModelBinding.ConfigurationID)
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
		connection, err := s.Catalog.Connection(configuration.Binding.ConnectionID)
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
	liveModel, choices, err := s.Live(ctx, row.SandboxID, row.ChatID)
	if err != nil {
		return nil
	}
	selected, err := s.acceptInitialModel(agent, liveModel)
	if err != nil {
		return nil
	}
	wanted, err := s.acceptInitialModel(agent, model)
	if err != nil || selected != wanted {
		return nil
	}
	if choices == nil {
		return nil
	}
	return append([]string{}, choices...)
}

func (s *Resolver) ValidateSessionEffort(ctx context.Context, row *conversationapi.Session, agent agentapi.Agent, model, effort string) error {
	if effort == "" {
		return nil
	}
	if choices := s.LiveReasoningEfforts(ctx, row, agent, model); choices != nil {
		for _, choice := range choices {
			if choice == effort {
				return nil
			}
		}
		return apperr.NewReasoningEffortUnavailable()
	}
	return s.ValidateEffort(agent, model, effort)
}

func (s *Resolver) ExecutionEffort(ctx context.Context, row *conversationapi.Session, model, effort string) string {
	effort = strings.TrimSpace(effort)
	if effort != "" || row == nil {
		return effort
	}
	agent, err := s.Agent(row)
	if err != nil {
		return ""
	}
	choices := s.LiveReasoningEfforts(ctx, row, agent, model)
	if choices == nil {
		choices = s.ReasoningEfforts(agent, model)
	}
	if len(choices) == 0 {
		return ""
	}
	if def := s.ToolDefaultEffort(agent, model); slices.Contains(choices, def) {
		return def
	}
	if slices.Contains(choices, "max") {
		return "max"
	}
	return choices[len(choices)-1]
}

// ToolDefaultEffort is the level a platform tool runs the model at when its
// catalog says; empty otherwise.
func (s *Resolver) ToolDefaultEffort(agent agentapi.Agent, requestedModel string) string {
	if agent.ModelBinding == nil || agent.ModelBinding.Kind != modelrouting.BindingConfiguration {
		return ""
	}
	configuration, err := s.Catalog.Configuration(agent.ModelBinding.ConfigurationID)
	if err != nil || configuration.Binding.Kind != modelrouting.BindingPlatform {
		return ""
	}
	id := strings.TrimSpace(requestedModel)
	if id == "" {
		id = strings.TrimSpace(configuration.Binding.ModelID)
	}
	return toolpolicy.DefaultReasoningEffort(string(configuration.Backend), id)
}
