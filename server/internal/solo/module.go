// Package solo assembles storage for Solo sessions and their saved transcripts.
package solo

import (
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/solo/api"
	"github.com/cocofhu/grasp/internal/solo/internal/store"
	"gorm.io/gorm"
)

// Records holds the Solo session and message operations used by the application.
type Records = store.Records

func NewRecords(db *gorm.DB) *Records { return store.NewRecords(db) }

// ProjectInstructions selects the user instruction fields for history assembly.
func ProjectInstructions(rows []models.SoloMessage) []api.Instruction {
	return store.ProjectInstructions(rows)
}
