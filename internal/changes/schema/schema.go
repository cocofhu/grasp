// Package schema registers the workspace change tables with the composition root.
package schema

import "github.com/cocofhu/grasp/internal/changes/internal/store"

// Tables returns the workspace change database models for a fresh installation.
func Tables() []any {
	return []any{&store.WorkspaceChangeBaseline{}, &store.WorkspaceChangeSnapshot{}, &store.WorkspaceChangeContent{}, &store.WorkspaceChangeGarbage{}}
}
