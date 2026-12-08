package store

import (
	"context"

	"github.com/cocofhu/grasp/internal/models"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/record"
	changesapi "github.com/cocofhu/grasp/internal/workspacechanges/api"
)

func (s *Records) WorkspaceResident(ctx context.Context, scope changesapi.Scope, name string, currentID uint) (*sandboxrecord.WorkspaceResident, error) {
	db := s.connection().WithContext(ctx)
	query := db.Model(&models.Sandbox{})
	if scope.Kind == changesapi.SoloOwner {
		query = query.Where("purpose = ? AND thread_id = ?", models.SandboxPurposeSolo, scope.OwnerID)
		if name == "" {
			query = query.Where("id = ?", currentID)
		}
	} else {
		query = query.Where("purpose = ? AND run_id = ?", "run", scope.OwnerID)
	}
	var row models.Sandbox
	var err error
	switch {
	case name != "":
		err = query.Where("name = ?", name).Take(&row).Error
	case scope.Kind == changesapi.RunOwner && scope.NodeID != "":
		row, err = NewRecords(db).runNode(scope.OwnerID, scope.NodeID)
	default:
		err = query.Order("updated_at DESC").Take(&row).Error
	}
	return &sandboxrecord.WorkspaceResident{
		ID: row.ID, Name: row.Name, NodeID: row.NodeID, Status: row.Status, CleanupPending: row.CleanupPending,
	}, err
}
