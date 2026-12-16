package engine

import (
	"net/http"
	"strings"

	modelconfigapi "github.com/cocofhu/grasp/internal/modelconfig/api"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/models"
)

// LaunchChoice is the optional model and repository selection on a start-run
// request. Set is false when the caller omitted the model. An empty ModelID is
// the primary model. Nil Repos takes every repository bound to the workflow.
type LaunchChoice struct {
	Owner           string
	Set             bool
	ConfigurationID string
	ModelID         string
	ReasoningEffort string
	ServiceTier     string
	Repos           *[]models.RepoChoice
}

// LaunchModelChoice preserves whether the caller supplied any model setting.
func LaunchModelChoice(configuration, model, effort, tier *string) LaunchChoice {
	var choice LaunchChoice
	settings := []struct {
		from *string
		to   *string
	}{
		{configuration, &choice.ConfigurationID},
		{model, &choice.ModelID},
		{effort, &choice.ReasoningEffort},
		{tier, &choice.ServiceTier},
	}
	for _, setting := range settings {
		if setting.from != nil {
			choice.Set = true
			*setting.to = strings.TrimSpace(*setting.from)
		}
	}
	return choice
}

// normalizeLaunchModel checks a launch choice against the first clarify
// Agent. An omitted choice is left unset. A present choice that does not
// match that Agent is rejected before any run row is written.
func (e *Engine) normalizeLaunchModel(graph *models.Graph, launch LaunchChoice) (LaunchChoice, error) {
	if !launch.Set {
		return LaunchChoice{}, nil
	}
	node := firstClarifySuccessNode(graph)
	if node == nil {
		return LaunchChoice{}, apperr.New(http.StatusBadRequest, apperr.LaunchModelNotClarify, "this workflow does not start with a clarification, so a launch model cannot be chosen", nil)
	}
	if e.skills == nil {
		return LaunchChoice{}, apperr.New(http.StatusServiceUnavailable, apperr.LaunchModelUnverifiable, "the launch model cannot be verified", nil)
	}
	profile := models.AgentProfile(node.Config)
	agent, ok := e.skills.Get(profile)
	if !ok {
		return LaunchChoice{}, errNodeAgentMissing(node.ID, profile)
	}
	// Launch choices follow the same workspace model inheritance as execution.
	if catalog, ok := e.skills.(interface {
		Effective(agentapi.Agent) agentapi.Agent
	}); ok {
		agent = catalog.Effective(agent)
	}
	cfg, modelID, effort, _, err := e.modelsForLaunch.Accept(agent.ModelBinding, launch.ConfigurationID, launch.ModelID, launch.ReasoningEffort)
	if err != nil {
		return LaunchChoice{}, err
	}
	tier := strings.TrimSpace(launch.ServiceTier)
	if _, err := modelconfigapi.ResolveServiceTier("", &tier, e.modelsForLaunch.ConfiguredServiceTiers(cfg, modelID)); err != nil {
		return LaunchChoice{}, err
	}
	return LaunchChoice{Set: true, ConfigurationID: cfg, ModelID: modelID, ReasoningEffort: effort, ServiceTier: tier}, nil
}

// firstClarifySuccessNode is the clarify Agent on the input node's success
// path.
func firstClarifySuccessNode(graph *models.Graph) *models.Node {
	if graph == nil {
		return nil
	}
	var inputID string
	for i := range graph.Nodes {
		if graph.Nodes[i].Type == models.NodeTypeInput {
			inputID = graph.Nodes[i].ID
			break
		}
	}
	if inputID == "" {
		return nil
	}
	var node *models.Node
	for _, edge := range graph.Edges {
		if edge.Source == inputID && edge.KindOrDefault() == models.EdgeSuccess {
			node = graph.FindNode(edge.Target)
			break
		}
	}
	if node == nil || !node.Caps.Clarify() {
		return nil
	}
	return node
}
