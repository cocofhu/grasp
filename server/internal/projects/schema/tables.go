// Package schema contributes the project tables to the server migration list.
package schema

import "github.com/cocofhu/grasp/internal/projects/internal/store"

func Tables() []any { return []any{&store.Project{}, &store.TaskSpace{}} }
