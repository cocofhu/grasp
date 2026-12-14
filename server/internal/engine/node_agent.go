package engine

import (
	"context"

	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/mcp/structured"
)

// runWorkKind reads work_kind from the run's clarified requirement ("" when
// absent), which decides whether root_cause is required.
func (e *Engine) runWorkKind(ctx context.Context, runID string) (string, error) {
	content, ok, err := e.store.LookupContent(ctx, runID, mcp.ClarifiedRequirementArtifactName)
	if err != nil || !ok {
		return "", err
	}
	return string(structured.ClarifiedWorkKind(content)), nil
}
