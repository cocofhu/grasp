// Package schema supplies the Solo tables at their original migration positions.
package schema

import "github.com/cocofhu/grasp/internal/solo/internal/store"

func Tables() []any { return store.Tables() }
