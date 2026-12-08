// Package workflowtest exposes fixtures and failure injection for Workflow tests.
package workflowtest

import (
	"github.com/cocofhu/grasp/internal/workflow/internal/app"
	"github.com/cocofhu/grasp/internal/workflow/internal/fixture"
	workflowgraph "github.com/cocofhu/grasp/internal/workflowgraph/models"
)

type Definition = fixture.WorkflowDef
type Version = fixture.WorkflowVersion

func SetRenameAgentProfileRefsFailHookForTest(fn func() error) func() {
	return app.SetRenameAgentProfileRefsFailHookForTest(fn)
}

func ValidGraph() workflowgraph.Graph { return fixture.ValidGraph() }
