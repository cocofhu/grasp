// Package schema exposes the Project table in the server's registration list.
package schema

import "github.com/cocofhu/grasp/internal/project/internal/store"

func Tables() []any { return []any{&store.Project{}} }
