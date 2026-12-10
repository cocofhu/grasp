// Package workspaceview provides the workflow facts displayed or used in Workspace.
package workspaceview

import (
	"github.com/cocofhu/grasp/internal/workflow/internal/store"
	workflowgraph "github.com/cocofhu/grasp/internal/workflowgraph/models"
	"gorm.io/gorm"
)

type Reader struct{ store *store.Store }

func New(db *gorm.DB) Reader { return Reader{store: store.New(db)} }

func (r Reader) Count() int64 { return r.store.Count() }

// Variables returns a workflow's own default variables with their stored values.
func (r Reader) Variables(workflowID string) []workflowgraph.WorkspaceVariable {
	return r.store.Variables(workflowID)
}
