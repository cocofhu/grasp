package run

import (
	"github.com/cocofhu/grasp/internal/run/api"
	"github.com/cocofhu/grasp/internal/run/internal/store"
	"gorm.io/gorm"
)

func NewWorkflowRunDeletion(db *gorm.DB) api.WorkflowRunDeletion {
	return store.NewWorkflowRunDeletion(db)
}
