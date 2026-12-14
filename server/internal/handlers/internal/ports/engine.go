package ports

import (
	"github.com/cocofhu/grasp/internal/engine"
	"github.com/cocofhu/grasp/internal/models"
)

// WorkflowCommands starts, resumes, and updates workflow Runs.
type WorkflowCommands interface {
	Cancel(runID string) error
	ResumeFrom(runID string, nodeID string) error
	StartRunFromPublished(workflowID string, inputs map[string]any, trigger string, tags []string, env []models.EnvEntry, owner ...string) (*models.Run, error)
	StartRunFromPublishedWithFirstMessage(workflowID string, inputs map[string]any, trigger string, priorityLabel string, tags []string, env []models.EnvEntry, title string, firstMessage *models.CompositeText, launch engine.LaunchChoice) (*models.Run, error)
	StartRunWithFirstMessage(workflowID string, inputs map[string]any, trigger string, priorityLabel string, tags []string, env []models.EnvEntry, title string, firstMessage *models.CompositeText, launch engine.LaunchChoice) (*models.Run, error)
	UpdateRunPriority(runID string, priorityLabel string) (*models.Run, error)
	UpdateRunTitle(runID string, title string) (*models.Run, error)
}

// Engine exposes workflow commands and snapshots used by HTTP entry points.
type Engine interface {
	WorkflowCommands
	Broker() *engine.Broker
	SegmentTasks(run models.Run, states []models.StateRun, want func(models.StateRun) bool) map[uint]string
	CancelClarifyTurn(runID, nodeID string) error
	CancelSessionTurn(runID, nodeID string, visitID uint, turnID string) error
	ReplyToVisit(visitID uint, runID, nodeID, key, text string, images []models.PromptImage, annotations []models.ReactAnnotation, refs []models.MessageReference, confirm, abort bool) error
	Reply(runID, nodeID, key, text string, images []models.PromptImage, picks []models.ReactAnnotation, refs []models.MessageReference, confirm, abort bool) error
}
