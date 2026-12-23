package selection

import (
	"context"
	"errors"
	"strings"

	"github.com/cocofhu/grasp/plugins/agent/api/agenterr"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	modelapi "github.com/cocofhu/grasp/plugins/agent/modelconfig/api"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
)

// Resolver computes per-session model settings. Catalog access is read-only,
// and a live probe can read only the currently attached chat.
type Resolver struct {
	Catalog modelapi.Selection
	Agents  interface {
		Get(string) (agentapi.Agent, bool)
		Effective(agentapi.Agent) agentapi.Agent
	}
	Effective func(agentapi.Agent) agentapi.Agent
	Live      func(ctx context.Context, sandboxID uint, chatID string) (selected string, efforts []string, err error)
}

// Route contains a fully validated next-turn selection.
type Route struct {
	ConfigurationID, ModelID, ReasoningEffort, ServiceTier string
}

// Patch distinguishes an omitted setting from a request to use the default.
type Patch struct {
	ConfigurationID, ModelID, ReasoningEffort, ServiceTier *string
}

// Initial validates the requested settings before a session is reserved.
func (s *Resolver) Initial(agent agentapi.Agent, in Route) (Route, error) {
	effective := agent
	if s.Effective != nil {
		effective = s.Effective(agent)
	}
	effective, err := SelectConfiguration(s.Catalog, effective, in.ConfigurationID)
	if err != nil {
		return Route{}, err
	}
	initialConfiguration := effective.ModelBinding.ConfigurationID
	initialModel, err := s.acceptInitialModel(effective, in.ModelID)
	if err != nil {
		return Route{}, err
	}
	serviceTier, err := modelapi.ResolveServiceTier("", &in.ServiceTier, s.serviceTiers(effective, initialModel))
	if err != nil {
		return Route{}, err
	}
	effort := strings.TrimSpace(in.ReasoningEffort)
	if effort == "" {
		effort = s.ConfiguredOpenCodeEffort(effective, initialModel)
	}
	if err := s.ValidateEffort(effective, initialModel, effort); err != nil {
		return Route{}, err
	}

	return Route{ConfigurationID: initialConfiguration, ModelID: initialModel, ReasoningEffort: effort, ServiceTier: serviceTier}, nil
}

// Change keeps omitted settings if supported by the newly selected model.
func (s *Resolver) Change(ctx context.Context, row *conversationapi.Session, patch Patch) (Route, error) {
	if s.Agents == nil {
		return Route{}, errors.New("conversation unavailable")
	}
	agent, ok := s.Agents.Get(row.AgentName)
	if !ok {
		return Route{}, agenterr.NewAgentNotFound(row.AgentName)
	}
	if s.Effective != nil {
		agent = s.Effective(agent)
	}
	configurationID := ConfigurationID(row)
	if patch.ConfigurationID != nil {
		configurationID = *patch.ConfigurationID
	}
	agent, err := SelectConfiguration(s.Catalog, agent, configurationID)
	if err != nil {
		return Route{}, err
	}
	configurationID = agent.ModelBinding.ConfigurationID
	model := ModelID(row)
	if patch.ModelID != nil {
		model = *patch.ModelID
	} else if patch.ConfigurationID != nil && configurationID != ConfigurationID(row) {
		model = ""
	}
	stored, err := s.acceptInitialModel(agent, model)
	if err != nil {
		return Route{}, err
	}
	effort, err := s.resolveSessionEffort(ctx, row, agent, stored, patch.ReasoningEffort)
	if err != nil {
		return Route{}, err
	}
	serviceTier, err := modelapi.ResolveServiceTier(row.CurrentServiceTier, patch.ServiceTier, s.serviceTiers(agent, stored))
	if err != nil {
		return Route{}, err
	}

	return Route{ConfigurationID: configurationID, ModelID: stored, ReasoningEffort: effort, ServiceTier: serviceTier}, nil
}

// Agent returns the effective agent for the selected model group.
func (s *Resolver) Agent(row *conversationapi.Session) (agentapi.Agent, error) {
	if s.Agents == nil {
		return agentapi.Agent{}, errors.New("conversation unavailable")
	}
	agent, ok := s.Agents.Get(row.AgentName)
	if !ok {
		return agentapi.Agent{}, agenterr.NewAgentNotFound(row.AgentName)
	}
	if s.Effective != nil {
		agent = s.Effective(agent)
	} else {
		agent = s.Agents.Effective(agent)
	}
	return SelectConfiguration(s.Catalog, agent, ConfigurationID(row))
}

// acceptInitialModel checks a Conversation start selection against the Agent's current
// model configuration. Empty means the primary model. The configuration itself
// is never updated.
func (s *Resolver) acceptInitialModel(agent agentapi.Agent, requested string) (string, error) {
	requested = strings.TrimSpace(requested)
	if requested == "" {
		return "", nil
	}
	if agent.ModelBinding == nil || agent.ModelBinding.Kind != modelrouting.BindingConfiguration || strings.TrimSpace(agent.ModelBinding.ConfigurationID) == "" {
		return "", agenterr.NewModelNotInConfiguration()
	}
	configuration, err := s.Catalog.Configuration(agent.ModelBinding.ConfigurationID)
	if err != nil || configuration.State != modelrouting.RoutingActive || configuration.Backend != clicatalog.Backend(strings.TrimSpace(string(agent.AcpBackend))) {
		return "", agenterr.NewModelNotInConfiguration()
	}
	if !modelrouting.AcceptsConfiguredModel(configuration.Binding, requested) {
		return "", agenterr.NewModelNotInConfiguration()
	}
	if configuration.Binding.Kind == modelrouting.BindingConnection {
		connection, connErr := s.Catalog.Connection(configuration.Binding.ConnectionID)
		if connErr != nil || !modelrouting.ModelInCatalog(connection, requested) {
			return "", agenterr.NewModelUnavailable()
		}
	}
	if requested == strings.TrimSpace(configuration.Binding.ModelID) {
		return "", nil
	}
	return requested, nil
}

func (s *Resolver) serviceTiers(agent agentapi.Agent, modelID string) []string {
	if agent.ModelBinding == nil || agent.ModelBinding.Kind != modelrouting.BindingConfiguration {
		return []string{}
	}
	return s.Catalog.ConfiguredServiceTiers(agent.ModelBinding.ConfigurationID, modelID)
}

// ServiceTiers describes the session's next-turn model, including its
// selected model group. It does not inherit a previous tool's capability.
func (s *Resolver) ServiceTiers(row *conversationapi.Session) []string {
	if row == nil {
		return []string{}
	}
	agent, err := s.Agent(row)
	if err != nil {
		return []string{}
	}
	return s.serviceTiers(agent, ModelID(row))
}
