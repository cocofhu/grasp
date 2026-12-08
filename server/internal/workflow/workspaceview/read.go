// Package workspaceview provides the workflow facts displayed or used in Workspace.
package workspaceview

import (
	"github.com/cocofhu/grasp/internal/models"
	"gorm.io/gorm"
)

type Reader struct{ db *gorm.DB }

func New(db *gorm.DB) Reader { return Reader{db: db} }

func (r Reader) Count() int64 {
	var n int64
	r.db.Model(&models.WorkflowDef{}).Count(&n)
	return n
}

// Variables returns a workflow's own default variables with their stored values.
func (r Reader) Variables(workflowID string) []models.WorkspaceVariable {
	var wf models.WorkflowDef
	if err := r.db.Select("id", "defaults").First(&wf, "id = ?", workflowID).Error; err != nil || wf.Defaults == nil {
		return nil
	}
	return wf.Defaults.Variables
}
