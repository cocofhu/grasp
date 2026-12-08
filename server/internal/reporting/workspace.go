package reporting

import (
	"github.com/cocofhu/grasp/internal/workflow/workspaceview"
	workspaceapi "github.com/cocofhu/grasp/internal/workspace/api"
)

// WorkspaceView combines the workspace profile and its workflow count.
type WorkspaceView struct {
	workspaceapi.Service
	workflows workspaceview.Reader
}

func NewWorkspaceView(profiles workspaceapi.Service, workflows workspaceview.Reader) *WorkspaceView {
	return &WorkspaceView{Service: profiles, workflows: workflows}
}

func (s *WorkspaceView) WorkflowCount() int64 {
	return s.workflows.Count()
}
