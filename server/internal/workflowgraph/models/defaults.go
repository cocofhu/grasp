package models

import (
	"time"

	"github.com/cocofhu/grasp/internal/repository"
)

// WorkspaceVariable is a workflow default variable definition (vars.* namespace).
// Shape aligns with Variable, plus an optional Secret flag for read masking.
type WorkspaceVariable struct {
	Name     string       `json:"name"`
	Type     VariableType `json:"type"` // string | paragraph | number | bool | select
	Value    any          `json:"value,omitempty"`
	Desc     string       `json:"desc,omitempty"`
	Ask      bool         `json:"ask,omitempty"`
	Required bool         `json:"required,omitempty"`
	Editable bool         `json:"editable,omitempty"`
	Options  string       `json:"options,omitempty"`
	Secret   bool         `json:"secret,omitempty"`
}

// WorkflowDefaults stores the workflow's variables and repository selections.
type WorkflowDefaults struct {
	Variables []WorkspaceVariable `json:"variables"`
	// Repos are the repositories bound to the workflow, in clone order. A run
	// takes all of them unless the launcher picks a subset.
	Repos []repository.RepoChoice `json:"repos,omitempty"`
}

// ExportSchemaVersion is the only supported envelope schema version.
const ExportSchemaVersion = 1

// ExportEnvelope is the portable JSON shape for workflow import/export.
// It intentionally omits runtime/instance fields (id, status, version, runs, …).
type ExportEnvelope struct {
	Defaults      *WorkflowDefaults `json:"defaults,omitempty"`
	SchemaVersion int               `json:"schemaVersion"`
	ExportedAt    time.Time         `json:"exportedAt"`
	Name          string            `json:"name"`
	Description   string            `json:"description"`
	NeedsRepo     bool              `json:"needsRepo"`
	Graph         Graph             `json:"graph"`
}
