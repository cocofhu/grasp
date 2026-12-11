package engine

import (
	"net/http"
	"strings"

	"github.com/cocofhu/grasp/internal/visitmodel"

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
	cfg, modelID, effort, _, err := visitmodel.New(e.db).Accept(agent, launch.ConfigurationID, launch.ModelID, launch.ReasoningEffort)
	if err != nil {
		return LaunchChoice{}, err
	}
	tier := strings.TrimSpace(launch.ServiceTier)
	if err := visitmodel.AcceptServiceTier(e.db, cfg, modelID, tier); err != nil {
		return LaunchChoice{}, err
	}
	return LaunchChoice{Set: true, ConfigurationID: cfg, ModelID: modelID, ReasoningEffort: effort, ServiceTier: tier}, nil
}

// firstClarifySuccessNode is the clarify Agent on the input node's success
// path: the first unguarded success edge, or the only success edge.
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
	var success []models.Edge
	for _, edge := range graph.Edges {
		if edge.Source == inputID && edge.KindOrDefault() == models.EdgeSuccess {
			success = append(success, edge)
		}
	}
	if len(success) == 0 {
		return nil
	}
	picked := -1
	for i := range success {
		if strings.TrimSpace(success[i].When) == "" {
			picked = i
			break
		}
	}
	if picked < 0 {
		if len(success) != 1 {
			return nil
		}
		picked = 0
	}
	node := graph.FindNode(success[picked].Target)
	if node == nil || !node.Caps.Clarify() {
		return nil
	}
	return node
}

func hasHumanMessages(msgs []models.ReactMessage) bool {
	for _, msg := range msgs {
		if msg.Role == models.ReactMessageRoleHuman {
			return true
		}
	}
	return false
}

// applyVisitLaunchModel writes the run's launch choice onto a brand-new
// clarify visit that has no human turn yet. A carried dialogue keeps the
// model it already had. rememberTurnRoute must run first: opening the sandbox
// still resets to the Agent primary, and that record must not clear this write.
func (e *Engine) applyVisitLaunchModel(conv *models.ReactConversation, run *models.Run, node *models.Node, iter int, msgs []models.ReactMessage) {
	if conv == nil || run == nil || node == nil {
		return
	}
	if hasHumanMessages(msgs) {
		if prev, ok := e.previousOpenConversation(run.ID, node.ID, iter); ok && prev.CurrentModelSet {
			conv.CurrentConfigurationID = prev.CurrentConfigurationID
			conv.CurrentModelID = prev.CurrentModelID
			conv.CurrentModelSet = true
			conv.CurrentReasoningEffort = prev.CurrentReasoningEffort
			conv.CurrentServiceTier = prev.CurrentServiceTier
		}
		return
	}
	if !run.LaunchModelSet || !node.Caps.Clarify() {
		return
	}
	target := firstClarifySuccessNode(&run.Graph)
	if target == nil || target.ID != node.ID {
		return
	}
	conv.CurrentConfigurationID = run.LaunchConfigurationID
	conv.CurrentModelID = run.LaunchModelID
	conv.CurrentModelSet = true
	conv.CurrentReasoningEffort = run.LaunchReasoningEffort
	conv.CurrentServiceTier = run.LaunchServiceTier
	var noNotice apperr.Code
	conv.ModelNotice = noNotice
}

// previousOpenConversation is the dialogue carried into this visit when the
// previous one was cancelled or failed before it finished.
func (e *Engine) previousOpenConversation(runID, nodeID string, iter int) (models.ReactConversation, bool) {
	var prev models.StateRun
	if err := e.db.Select("iteration", "status").
		Where("run_id = ? AND node_id = ? AND iteration < ?", runID, nodeID, iter).
		Order("iteration desc, id desc").First(&prev).Error; err != nil {
		return models.ReactConversation{}, false
	}
	if prev.Status != models.NodeRunStatusFailed && prev.Status != models.NodeRunStatusCancelled {
		return models.ReactConversation{}, false
	}
	var conv models.ReactConversation
	if err := e.db.Where("run_id = ? AND node_id = ? AND iteration = ?", runID, nodeID, prev.Iteration).
		Order("id desc").First(&conv).Error; err != nil || conv.Done {
		return models.ReactConversation{}, false
	}
	return conv, true
}
