package workspace_test

import (
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/workspace"
	"github.com/cocofhu/grasp/internal/workspace/api"
	"github.com/cocofhu/grasp/internal/workspace/workspacetest"
)

func TestWorkspaceProfileReader(t *testing.T) {
	t.Run("storage", func(t *testing.T) {
		workspacetest.CheckProfileReader(t, func(t *testing.T, profile *api.Profile) api.ProfileReader {
			t.Helper()
			db, err := databasetest.OpenSQLite(":memory:")
			if err != nil {
				t.Fatal(err)
			}
			sqlDB, err := db.DB()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = sqlDB.Close() })
			if err = db.Delete(&models.Workspace{}, "id = ?", models.WorkspaceID).Error; err != nil {
				t.Fatal(err)
			}
			if profile != nil {
				if err = db.Create(&models.Workspace{
					ID: profile.ID, Name: profile.Name, Description: profile.Description,
					UnknownModelDisplayName: profile.UnknownModelDisplayName,
					CreatedAt:               profile.CreatedAt, UpdatedAt: profile.UpdatedAt,
				}).Error; err != nil {
					t.Fatal(err)
				}
			}
			return workspace.New(db)
		})
	})
	t.Run("fake", func(t *testing.T) {
		workspacetest.CheckProfileReader(t, func(_ *testing.T, profile *api.Profile) api.ProfileReader {
			return workspacetest.ProfileReader{Profile: profile}
		})
	})
}
