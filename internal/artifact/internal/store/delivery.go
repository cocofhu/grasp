package store

import (
	"context"

	"gorm.io/gorm/clause"

	artifactschema "github.com/cocofhu/grasp/internal/artifact/schema"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

// DeliveryReceipt holds the receipt prepared for a single delivery attempt.
type DeliveryReceipt struct {
	db  database.Handle
	row *artifactschema.ArtifactDelivery
}

func NewDeliveryReceipt(db database.Handle, row *artifactschema.ArtifactDelivery) *DeliveryReceipt {
	return &DeliveryReceipt{db: db, row: row}
}

func (r *DeliveryReceipt) InsertDelivery(ctx context.Context) (bool, error) {
	result := r.db.For(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(r.row)
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected > 0, nil
}

// Reload reads the existing receipt after an insert found a duplicate.
func (r *DeliveryReceipt) Reload(ctx context.Context) error {
	return r.db.For(ctx).WithContext(ctx).First(r.row, "id = ?", r.row.ID).Error
}
