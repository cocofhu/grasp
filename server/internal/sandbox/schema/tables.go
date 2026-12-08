// Package schema supplies the Sandbox tables at their original migration positions.
package schema

import "github.com/cocofhu/grasp/internal/sandbox/internal/store"

func Tables() []any { return store.Tables() }
