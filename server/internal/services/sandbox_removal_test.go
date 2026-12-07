package services

import (
	"context"
	"errors"
	"testing"

	"github.com/cocofhu/grasp/internal/models"
	"gorm.io/gorm"
)

func TestSandboxDeleteFailureKeepsCleanupRowAndScope(t *testing.T) {
	db := newTestDB(t)
	ds := &dockerState{}
	s := newSandboxService(t, db, ds)
	row := &models.Sandbox{
		Name: "grasp-sb-delete-failure", Purpose: models.SandboxPurposeSolo,
		Status: models.SandboxStatusRunning, RunID: "solo-delete-failure",
	}
	if err := db.Create(row).Error; err != nil {
		t.Fatal(err)
	}
	ds.setStatus(row.Name, "running")
	ds.host.SetActiveNode(row.RunID, "resident-node", nil, "")
	var destroyedIDs []uint
	s.SetSoloSandboxDestroyHook(func(id uint) { destroyedIDs = append(destroyedIDs, id) })

	deleteErr := errors.New("resident row delete failed")
	const callback = "test:fail_resident_row_delete"
	if err := db.Callback().Delete().Before("gorm:delete").Register(callback, func(tx *gorm.DB) {
		if tx.Statement.Table == "sandboxes" {
			tx.AddError(deleteErr)
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Callback().Delete().Remove(callback) })

	if err := s.Destroy(context.Background(), row.ID); !errors.Is(err, deleteErr) {
		t.Fatalf("destroy error = %v, want %v", err, deleteErr)
	}
	var saved models.Sandbox
	if err := db.First(&saved, row.ID).Error; err != nil || saved.Status != models.SandboxStatusStopped || !saved.CleanupPending {
		t.Fatalf("released record: status=%q cleanup=%v err=%v", saved.Status, saved.CleanupPending, err)
	}
	if len(destroyedIDs) != 1 || destroyedIDs[0] != row.ID {
		t.Fatalf("Solo destroy hook = %v", destroyedIDs)
	}
	if active := ds.host.ActiveNode(row.RunID); active != "resident-node" {
		t.Fatalf("scope released before deletion committed, active node = %q", active)
	}
}
