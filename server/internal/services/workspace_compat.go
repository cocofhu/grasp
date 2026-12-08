package services

import (
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/workflow/workspaceview"
	"github.com/cocofhu/grasp/internal/workspace"
	workspaceapi "github.com/cocofhu/grasp/internal/workspace/api"
	"gorm.io/gorm"
)

// WorkspaceService keeps the existing composition and reporting entry points
// while Workspace and Workflow provide their own data.
type WorkspaceService struct {
	db        *gorm.DB
	workspace *workspace.Service
	workflows workspaceview.Reader
}

func NewWorkspaceService(db *gorm.DB) *WorkspaceService {
	return &WorkspaceService{db: db, workspace: workspace.New(db), workflows: workspaceview.New(db)}
}

func (s *WorkspaceService) Workspace() (workspaceapi.Profile, error) {
	if s == nil {
		return workspaceapi.Profile{}, workspaceapi.ErrWorkspaceMissing
	}
	return s.workspace.Workspace()
}

func (s *WorkspaceService) Update(name, description, unknownModelDisplayName *string) (workspaceapi.Profile, error) {
	return s.workspace.Update(workspaceapi.WorkspacePatch{
		Name: name, Description: description, UnknownModelDisplayName: unknownModelDisplayName,
	})
}

func (s *WorkspaceService) TokenBreakdown() workspaceapi.TokenBreakdown {
	return s.workspace.TokenBreakdown()
}

func (s *WorkspaceService) WorkflowCount() int64 {
	return s.workflows.Count()
}

func (s *WorkspaceService) VariablesForWorkflow(workflowID string) []models.WorkspaceVariable {
	return s.workflows.Variables(workflowID)
}
