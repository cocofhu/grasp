package services

import (
	"github.com/cocofhu/grasp/internal/models"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox"

	"gorm.io/gorm"
)

func runNodeSandboxRow(db *gorm.DB, runID, nodeID string) (models.Sandbox, error) {
	return sandboxrecords.ReadRunNode(db, runID, nodeID)
}
