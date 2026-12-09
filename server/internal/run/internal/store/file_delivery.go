package store

import (
	"context"

	"github.com/cocofhu/grasp/internal/database"
	"gorm.io/gorm"
)

type FileDeliveryFlags struct{ db database.Handle }

func NewFileDeliveryFlags(db *gorm.DB) *FileDeliveryFlags {
	return &FileDeliveryFlags{db: database.NewHandle(db)}
}

func (f *FileDeliveryFlags) MarkStateFileDelivery(ctx context.Context, stateRunID uint) error {
	return f.db.For(ctx).Table("state_runs").Where("id = ?", stateRunID).UpdateColumn("has_file_deliveries", true).Error
}

func (f *FileDeliveryFlags) MarkConversationFileDelivery(ctx context.Context, runID, nodeID string, iteration int) error {
	return f.db.For(ctx).Table("react_conversations").Where("run_id = ? AND node_id = ? AND iteration = ?", runID, nodeID, iteration).
		UpdateColumn("has_file_deliveries", true).Error
}
