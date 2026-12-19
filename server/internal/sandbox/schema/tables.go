// Package schema supplies the Sandbox tables for a new installation.
package schema

import "github.com/cocofhu/grasp/internal/sandbox/internal/store"

func Tables() []any { return store.Tables() }
