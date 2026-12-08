package run

import (
	"time"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/run/internal/store"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func WriteReferenceRows(db *gorm.DB, runID, nodeID, userID string, out []models.MessageReference) error {
	rows := make([]store.RunReference, 0, len(out))
	for i := range out {
		out[i].UserID = userID
		ref := out[i]
		created := ref.CreatedAt
		if created.IsZero() {
			created = time.Now()
		}
		rows = append(rows, store.RunReference{ID: ref.ID, RunID: runID, NodeID: nodeID, UserID: userID,
			Kind: ref.Kind, Target: ref.Target, Title: ref.Title, Anchor: ref.Anchor, CreatedAt: created})
	}
	// A turn restored after a restart pins again; the latest anchor wins.
	return db.Clauses(clause.OnConflict{UpdateAll: true}).Create(&rows).Error
}

// ExistsForReference checks the run record before resolving a frozen reference.
func (s *Service) ExistsForReference(runID string) bool {
	return s.db.Select("id").First(&models.Run{}, "id = ?", runID).Error == nil
}

// AttachedReference reads a reference frozen onto this workflow run.
func (s *Service) AttachedReference(runID, refID string) (*models.MessageReference, bool) {
	var row store.RunReference
	if err := s.db.Where("id = ? AND run_id = ?", refID, runID).First(&row).Error; err != nil {
		return nil, false
	}
	return &models.MessageReference{
		ID: row.ID, Kind: row.Kind, Target: row.Target,
		Title: row.Title, Anchor: row.Anchor, UserID: row.UserID,
	}, true
}
