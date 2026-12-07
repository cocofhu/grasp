package sandboxops

import (
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
)

// Scope carries the original MCP Host through the Solo sandbox lifecycle.
type Scope struct {
	host *mcp.Host
}

// BindScope binds the persisted sandbox scope source to the shared Host.
func BindScope(host *mcp.Host, source mcp.ScopeSource) *Scope {
	host.AddScopeSource(source)
	return &Scope{host: host}
}

func (s *Scope) ActivateSolo(runID string, capabilities *models.AgentCapabilities, language lang.Tag) {
	s.host.SetActiveNode(runID, models.SoloNodeID, capabilities, language)
}

// ReleaseSolo releases only namespaces owned by a Solo sandbox.
func (s *Scope) ReleaseSolo(purpose models.SandboxPurpose, runID, reason string) {
	if runID == "" || purpose != models.SandboxPurposeSolo {
		return
	}
	s.host.ReleaseRun(runID, reason)
}

func (s *Scope) TakeSoloAsks(runID string) ([]models.ReactQuestion, []models.ReactForm) {
	questions := s.host.TakePendingQuestions(runID, models.SoloNodeID)
	forms := s.host.TakePendingForms(runID, models.SoloNodeID)
	return questions, forms
}
