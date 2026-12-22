// Package schema exposes the Repository table in the server's registration list.
package schema

import "github.com/cocofhu/grasp/plugins/projects/repositories/internal/store"

func Tables() []any { return []any{&store.Repository{}} }
