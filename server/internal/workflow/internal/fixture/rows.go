// Package fixture provides Workflow rows for tests against the real tables.
package fixture

import (
	"github.com/cocofhu/grasp/internal/workflow/api"
	"github.com/cocofhu/grasp/internal/workflow/internal/store"
)

// WorkflowDef and WorkflowVersion retain the production field tags and table naming in fixtures.
type WorkflowDef store.WorkflowDef

type WorkflowVersion store.WorkflowVersion

func (d WorkflowDef) Status() string { return api.Definition(d).Status() }
