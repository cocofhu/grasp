// Package schema registers the workspace change tables with the composition root.
package schema

import "github.com/cocofhu/grasp/internal/workspacechanges/internal/legacy"

// Tables returns the workspace change database models in migration order.
func Tables() []any { return legacy.Tables() }
