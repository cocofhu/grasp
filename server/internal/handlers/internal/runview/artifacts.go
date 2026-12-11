package runview

import (
	"context"

	"github.com/cocofhu/grasp/internal/artifact/api"
)

type artifactReader interface {
	ByRun(context.Context, string) []api.Artifact
	BySession(context.Context, string) []api.Artifact
}

// SessionArtifacts projects one run's products or a personal session's history.
func SessionArtifacts(ctx context.Context, artifacts artifactReader, sessionID, runID string, workflow bool) []api.Artifact {
	if workflow {
		return artifacts.ByRun(ctx, runID)
	}
	items := artifacts.BySession(ctx, sessionID)
	if runID == "" {
		return items
	}
	seen := make(map[string]bool, len(items))
	for _, item := range items {
		seen[item.ID] = true
	}
	for _, item := range artifacts.ByRun(ctx, runID) {
		if !seen[item.ID] {
			items = append(items, item)
		}
	}
	return items
}
