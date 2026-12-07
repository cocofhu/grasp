// Package shareview reads run-owned state for share links.
package shareview

import (
	"context"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/run/sharefacts"
	"gorm.io/gorm"
)

// Lookup reads run state using the database context bound by the composition
// root. These lookups retain the context of the original Share SQL.
type Lookup struct {
	db *gorm.DB
}

func New(db *gorm.DB) Lookup {
	return Lookup{db: db}
}

func (l Lookup) Run(ctx context.Context, id string) (sharefacts.Run, error) {
	return l.RefreshRun(ctx, id, sharefacts.Run{})
}

// RefreshRun rereads a snapshot, retaining its fields if no row can be read.
func (l Lookup) RefreshRun(_ context.Context, id string, current sharefacts.Run) (sharefacts.Run, error) {
	row := models.Run{ID: current.ID, Status: current.Status, Graph: current.Graph}
	err := l.db.First(&row, "id = ?", id).Error
	return runFacts(row), err
}

func (l Lookup) Runs(_ context.Context, ids []string) ([]sharefacts.Run, error) {
	var rows []models.Run
	err := l.db.Where("id IN ?", ids).Find(&rows).Error
	runs := make([]sharefacts.Run, len(rows))
	for i, row := range rows {
		runs[i] = runFacts(row)
	}
	return runs, err
}

func runFacts(row models.Run) sharefacts.Run {
	return sharefacts.Run{ID: row.ID, Status: row.Status, Graph: row.Graph}
}

func (l Lookup) LatestGate(_ context.Context, runID, nodeID string) (sharefacts.Gate, error) {
	var row models.Gate
	err := l.db.Where("run_id = ? AND node_id = ?", runID, nodeID).
		Order("iteration desc, id desc").First(&row).Error
	return gateFacts(row), err
}

func (l Lookup) Gate(_ context.Context, id uint) (sharefacts.Gate, error) {
	var row models.Gate
	err := l.db.First(&row, "id = ?", id).Error
	return gateFacts(row), err
}

func gateFacts(row models.Gate) sharefacts.Gate {
	return sharefacts.Gate{
		ID: row.ID, RunID: row.RunID, NodeID: row.NodeID, Iteration: row.Iteration,
		Title: row.Title, BodyMd: row.BodyMd, Actions: row.Actions, Form: row.Form,
		UpstreamNodeID: row.UpstreamNodeID, Resolved: row.Resolved,
	}
}

func (l Lookup) LatestReview(_ context.Context, runID, nodeID string) (sharefacts.Conversation, error) {
	var row models.ReactConversation
	err := l.db.Where("run_id = ? AND node_id = ?", runID, nodeID).
		Order("iteration desc, id desc").First(&row).Error
	return conversationFacts(row), err
}

func (l Lookup) Review(_ context.Context, runID, nodeID string, iteration int) (sharefacts.Conversation, error) {
	var row models.ReactConversation
	err := l.db.Where("run_id = ? AND node_id = ? AND iteration = ?", runID, nodeID, iteration).
		First(&row).Error
	return conversationFacts(row), err
}

func conversationFacts(row models.ReactConversation) sharefacts.Conversation {
	return sharefacts.Conversation{ID: row.ID, Iteration: row.Iteration, Done: row.Done}
}

func (l Lookup) LatestState(_ context.Context, runID, nodeID string, iteration int) (models.NodeRunStatus, error) {
	var row models.StateRun
	err := l.db.Where("run_id = ? AND node_id = ? AND iteration = ?", runID, nodeID, iteration).
		Order("id desc").First(&row).Error
	return row.Status, err
}
