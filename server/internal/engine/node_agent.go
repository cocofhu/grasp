package engine

import (
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/mcp/structured"
)

// runWorkKind reads work_kind from the run's clarified requirement ("" when
// absent), which decides whether root_cause is required.
func (e *Engine) runWorkKind(runID string) string {
	content, ok := e.store.Get(runID, mcp.ClarifiedRequirementArtifactName)
	if !ok {
		return ""
	}
	return string(structured.ClarifiedWorkKind(content))
}
