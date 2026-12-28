package store

import (
	"context"
	"errors"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	artifactschema "github.com/cocofhu/grasp/plugins/artifact/schema"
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
	// LockReply already holds the session lock shared with registration.
	// An ID-only retry cannot replace a pending upload with another revision.
	db := r.db.For(ctx)
	var registered artifactschema.ArtifactRegistration
	err := db.Clauses(clause.Locking{Strength: "UPDATE"}).Select("artifact_id", "revision").Where("id = ?", r.row.ID).Take(&registered).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return false, err
	}
	if err == nil && (registered.ArtifactID != r.row.ArtifactID || registered.Revision != r.row.Revision) {
		return false, errors.New("operation registered a different revision")
	}
	result := db.Clauses(clause.OnConflict{DoNothing: true}).Create(r.row)
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected > 0, nil
}

// Reload reads the existing receipt after an insert found a duplicate.
func (r *DeliveryReceipt) Reload(ctx context.Context) error {
	return r.db.For(ctx).WithContext(ctx).First(r.row, "id = ?", r.row.ID).Error
}
