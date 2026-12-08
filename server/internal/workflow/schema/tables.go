// Package schema supplies the workflow tables in their existing registration slots.
package schema

import "github.com/cocofhu/grasp/internal/workflow/internal/store"

func Tables() []any { return []any{&store.WorkflowDef{}, &store.WorkflowVersion{}} }
