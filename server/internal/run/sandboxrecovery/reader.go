// Package sandboxrecovery reads the saved run inputs used to recover a sandbox.
package sandboxrecovery

import (
	"context"
	"errors"

	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/models"
	runapi "github.com/cocofhu/grasp/internal/run/api"
	"gorm.io/gorm"
)

func (r *Reader) WorkflowMCPToken(ctx context.Context, runID string) (string, error) {
	var run models.Run
	if err := database.NewHandle(r.db).For(ctx).Select("mcp_token").Take(&run, "id = ?", runID).Error; err != nil {
		return "", err
	}
	if run.McpToken == "" {
		return "", errors.New("workflow run has no MCP binding")
	}
	return run.McpToken, nil
}

// WorkflowEnvironment also identifies session runs without custom variables.
// Solo residents have an artifact run ID but no corresponding workflow run.
func (r *Reader) WorkflowEnvironment(ctx context.Context, runID string) ([]models.EnvEntry, bool, error) {
	var run models.Run
	err := database.NewHandle(r.db).For(ctx).Select("sandbox_env").
		Take(&run, "id = ? AND execution_version = ?", runID, models.RunExecutionSession).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	return run.SandboxEnv, err == nil, err
}

type Reader struct {
	db *gorm.DB
}

func New(db *gorm.DB) *Reader {
	return &Reader{db: db}
}

// Cancelled reports whether the saved Run authorizes cancellation cleanup.
func (r *Reader) Cancelled(runID string) bool {
	var run models.Run
	return r.db.Select("status").First(&run, "id = ?", runID).Error == nil && run.Status == models.RunStatusCancelled
}

// Run reads the frozen graph from the existing database connection.
func (r *Reader) Run(runID, nodeID, profile string) (runapi.SandboxRecoveryRun, error) {
	var run models.Run
	if err := r.db.First(&run, "id = ?", runID).Error; err != nil {
		return runapi.SandboxRecoveryRun{}, err
	}
	input := runapi.SandboxRecoveryRun{
		ID: run.ID, WorkflowID: run.WorkflowID, WorkflowName: run.WorkflowName,
		Cancelled: run.Status == models.RunStatusCancelled,
	}
	if input.Cancelled {
		return input, nil
	}
	for i := range run.Graph.Nodes {
		node := &run.Graph.Nodes[i]
		if node.ID != nodeID {
			continue
		}
		if models.AgentProfile(node.Config) == profile {
			input.Node = &runapi.SandboxRecoveryNode{
				ID: node.ID, Type: string(node.Type), Config: node.Config,
				Capabilities: recoveryCapabilities(node.Caps), Language: node.EffectiveLanguage(),
			}
			if run.Repos != nil {
				input.Repos = make([]runapi.SandboxRecoveryRepo, len(run.Repos))
				for i, repo := range run.Repos {
					input.Repos[i] = runapi.SandboxRecoveryRepo(repo)
				}
			}
		}
		break
	}
	return input, nil
}

func recoveryCapabilities(caps *models.AgentCapabilities) *runapi.SandboxRecoveryCapabilities {
	if caps == nil {
		return nil
	}
	out := &runapi.SandboxRecoveryCapabilities{
		Interaction: string(caps.Interaction), Review: caps.Review, Tools: caps.Tools,
		Reads: caps.Reads, MaxRounds: caps.MaxRounds,
	}
	if caps.Writes != nil {
		out.Writes = make([]runapi.SandboxRecoveryProduct, len(caps.Writes))
		for i, write := range caps.Writes {
			out.Writes[i] = runapi.SandboxRecoveryProduct(write)
		}
	}
	return out
}

func (r *Reader) Vars(runID string) (map[string]any, error) {
	var variables []models.RunVariable
	if err := r.db.Where("run_id = ?", runID).Find(&variables).Error; err != nil {
		return nil, err
	}
	vars := make(map[string]any, len(variables))
	for _, variable := range variables {
		vars[variable.Name] = variable.Value
	}
	return vars, nil
}

func (r *Reader) Route(runID, nodeID string) (runapi.SandboxRecoveryRoute, error) {
	var conversation models.ReactConversation
	err := r.db.Where("run_id = ? AND node_id = ?", runID, nodeID).Order("iteration desc, id desc").First(&conversation).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return runapi.SandboxRecoveryRoute{}, nil
	}
	if err != nil {
		return runapi.SandboxRecoveryRoute{}, err
	}
	return runapi.SandboxRecoveryRoute{
		Applied: conversation.AppliedModelSet, ConfigurationID: conversation.AppliedConfigurationID,
		ModelID: conversation.AppliedModelID, ReasoningEffort: conversation.AppliedReasoningEffort,
		ServiceTier: conversation.AppliedServiceTier,
	}, nil
}
