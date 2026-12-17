package run

import (
	"github.com/cocofhu/grasp/internal/run/api"
	"github.com/cocofhu/grasp/internal/run/internal/store"
	"gorm.io/gorm"
)

// NewWorkflowRunDeletion restricts the production cascade to session runs when
// sessionOnly is set. A full purge also removes archived records.
func NewWorkflowRunDeletion(db *gorm.DB, sessionOnly bool) api.WorkflowRunDeletion {
	return store.NewWorkflowRunDeletion(db, sessionOnly)
}
