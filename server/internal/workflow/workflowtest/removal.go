package workflowtest

import (
	"github.com/cocofhu/grasp/internal/artifact"
	"github.com/cocofhu/grasp/internal/lifecycle"
	"github.com/cocofhu/grasp/internal/run"
	"github.com/cocofhu/grasp/internal/workflow"
	"gorm.io/gorm"
)

// NewRemoval wires the production workflow removal work unit for tests.
func NewRemoval(db *gorm.DB) *lifecycle.WorkflowRemoval {
	return lifecycle.NewWorkflowRemoval(
		db,
		run.NewWorkflowRunDeletion(db),
		artifact.NewWorkflowArtifactDeletion(db),
		workflow.NewDefinitionDeletion(db),
	)
}
