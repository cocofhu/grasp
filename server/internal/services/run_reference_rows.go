package services

import (
	"time"

	"github.com/cocofhu/grasp/internal/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func writeRunReferenceRows(db *gorm.DB, runID, nodeID, userID string, out []models.MessageReference) error {
	rows := make([]models.RunReference, 0, len(out))
	for i := range out {
		out[i].UserID = userID
		ref := out[i]
		created := ref.CreatedAt
		if created.IsZero() {
			created = time.Now()
		}
		rows = append(rows, models.RunReference{ID: ref.ID, RunID: runID, NodeID: nodeID, UserID: userID,
			Kind: ref.Kind, Target: ref.Target, Title: ref.Title, Anchor: ref.Anchor, CreatedAt: created})
	}
	// A turn restored after a restart pins again; the latest anchor wins.
	return db.Clauses(clause.OnConflict{UpdateAll: true}).Create(&rows).Error
}
