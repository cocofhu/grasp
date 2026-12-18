package workspace_test

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/workspace"
	workspaceapi "github.com/cocofhu/grasp/internal/workspace/api"
)

func TestWorkspaceMissingRowReportsError(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "workspace.db"))
	if err != nil {
		t.Fatal(err)
	}
	svc := workspace.New(db)
	if ws, err := svc.Workspace(); err != nil || ws.ID != models.WorkspaceID {
		t.Fatalf("%+v %v", ws, err)
	}
	if err = db.Delete(&models.Workspace{}, "id = ?", models.WorkspaceID).Error; err != nil {
		t.Fatal(err)
	}
	if _, err = svc.Workspace(); !errors.Is(err, workspaceapi.ErrWorkspaceMissing) {
		t.Fatal(err)
	}
}
