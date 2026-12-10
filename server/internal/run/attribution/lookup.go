// Package attribution looks up the run names recorded with token usage.
package attribution

import (
	"context"

	"github.com/cocofhu/grasp/internal/models"
	"gorm.io/gorm"
)

// Lookup reads run attribution from the database supplied by the composition root.
type Lookup struct {
	db *gorm.DB
}

func New(db *gorm.DB) Lookup {
	return Lookup{db: db}
}

func (l Lookup) TokenAttribution(ctx context.Context, runID string) (workflowID, workflowName, title string) {
	var run models.Run
	err := l.db.WithContext(ctx).Select("id", "workflow_id", "workflow_name", "title").
		Where("id = ?", runID).Limit(1).Find(&run).Error
	if err != nil || run.ID == "" {
		return "", "", ""
	}
	return run.WorkflowID, run.WorkflowName, run.Title
}
