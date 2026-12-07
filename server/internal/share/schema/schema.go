// Package schema registers the share tables with the composition root.
package schema

import "github.com/cocofhu/grasp/internal/share/compatrows"

// Tables returns the share database models in migration order.
func Tables() []any { return compatrows.Tables() }
