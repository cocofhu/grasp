// Package schema contributes the folder tables to the server migration list.
package schema

import "github.com/cocofhu/grasp/internal/folders/internal/store"

func Tables() []any { return []any{&store.Folder{}, &store.TaskSpace{}} }
