package workflowtest

import (
	"github.com/cocofhu/grasp/internal/artifact"
	"github.com/cocofhu/grasp/internal/lifecycle"
	"github.com/cocofhu/grasp/internal/run"
	"github.com/cocofhu/grasp/internal/workflow"
	"gorm.io/gorm"
)

// NewRemoval wires an unrestricted cascade, including historical runs.
func NewRemoval(db *gorm.DB) *lifecycle.WorkflowRemoval {
	return newRemoval(db, false)
}

// NewSessionRemoval mirrors the history-preserving cascade exposed by the server.
func NewSessionRemoval(db *gorm.DB, cleanups ...lifecycle.RunCleanup) *lifecycle.WorkflowRemoval {
	return newRemoval(db, true, cleanups...)
}

func newRemoval(db *gorm.DB, sessionOnly bool, cleanups ...lifecycle.RunCleanup) *lifecycle.WorkflowRemoval {
	return lifecycle.NewWorkflowRemoval(
		db,
		run.NewWorkflowRunDeletion(db, sessionOnly),
		artifact.NewWorkflowArtifactDeletion(db),
		workflow.NewDefinitionDeletion(db),
		cleanups...,
	)
}
