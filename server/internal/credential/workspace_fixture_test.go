package credential_test

import (
	"github.com/cocofhu/grasp/internal/workspace"
	workspaceapi "github.com/cocofhu/grasp/internal/workspace/api"
	"github.com/cocofhu/grasp/internal/workspace/workspacetest"
	"gorm.io/gorm"
)

func createWorkspaceFixture(db *gorm.DB, name, description string) (workspaceapi.Profile, error) {
	if err := workspacetest.SeedProfile(db, name, description); err != nil {
		return workspaceapi.Profile{}, err
	}
	return workspace.New(db).Workspace()
}
