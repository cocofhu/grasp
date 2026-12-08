// Package schema supplies the Run tables at their original registration positions.
package schema

import "github.com/cocofhu/grasp/internal/run/internal/store"

func References() []any { return []any{&store.RunReference{}} }
