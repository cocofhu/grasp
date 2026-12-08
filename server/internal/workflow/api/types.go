// Package api defines Workflow data and the operations used by its callers.
package api

import (
	"time"

	"github.com/cocofhu/grasp/internal/lang"
	workflowgraph "github.com/cocofhu/grasp/internal/workflowgraph/models"
)

// Definition is the editable workflow head. Graph/Name/Description always
// equal the WorkflowVersion row numbered Version (the latest save).
type Definition struct {
	Defaults    *workflowgraph.WorkflowDefaults `json:"defaults,omitempty"`
	ID          string                          `json:"id"`
	Name        string                          `json:"name"`
	Description string                          `json:"description"`
	// Version is the latest saved WorkflowVersion number.
	Version int `json:"version"`
	// PublishedVersion is the version /v1 API runs execute; 0 = never published.
	PublishedVersion int  `json:"publishedVersion"`
	NeedsRepo        bool `json:"needsRepo"`
	// ShowOnHome gates Home cards + Home workflow search.
	ShowOnHome bool                `json:"showOnHome"`
	Graph      workflowgraph.Graph `json:"-"`
	CreatedAt  time.Time           `json:"-"`
	UpdatedAt  time.Time           `json:"updatedAt"`
	LastRunAt  *time.Time          `json:"lastRunAt,omitempty"`
}

// Workflow status values derived by WorkflowDef.Status.
const (
	WorkflowStatusDraft     = "draft"
	WorkflowStatusPublished = "published"
)

// Status is published when the latest saved version is the published one.
func (w Definition) Status() string {
	if w.PublishedVersion > 0 && w.PublishedVersion == w.Version {
		return WorkflowStatusPublished
	}
	return WorkflowStatusDraft
}

// Version is one immutable saved revision of a workflow. Every save
// with changed content appends Version+1; publishing stamps PublishedAt.
type Version struct {
	ID          uint                `json:"-"`
	WorkflowID  string              `json:"workflowId"`
	Version     int                 `json:"version"`
	Graph       workflowgraph.Graph `json:"-"`
	Name        string              `json:"name"`
	Description string              `json:"description"`
	NodeCount   int                 `json:"nodeCount"`
	// Source is save | restore | import.
	Source       VersionSource `json:"source"`
	RestoredFrom *int          `json:"restoredFrom,omitempty"`
	CreatedAt    time.Time     `json:"createdAt"`
	PublishedAt  *time.Time    `json:"publishedAt,omitempty"`
}

// VersionSource records how a WorkflowVersion was created.
//
//grasp:enum
type VersionSource string

const (
	VersionSourceSave    VersionSource = "save"
	VersionSourceRestore VersionSource = "restore"
	VersionSourceImport  VersionSource = "import"
)

// MaxUnpinnedWorkflowVersions caps unpublished, run-unreferenced versions kept
// per workflow. Published and run-referenced versions are always kept.
const MaxUnpinnedWorkflowVersions = 200

// Catalog is the read port used by the workspace's HTTP entry points.
type Catalog interface {
	List() []Definition
	Get(id string) (Definition, bool)
	Catalog() []Definition
	CopyPreview(lang.Tag, string) (string, string, string, error)
	PublishedSnapshot(Definition) (Version, bool)
	PublishedSnapshots([]Definition) map[string]Version
}

// Editor changes workflow definitions and creates revisions.
type Editor interface {
	Save(*Definition) error
	Copy(sourceID, name string) (Definition, error)
	Import(lang.Tag, []byte) (Definition, error)
	Publish(id string) (Definition, error)
	Restore(id string, version int) (Definition, error)
	UpdateShowOnHome(id string, show bool) (Definition, error)
	RenameAgentProfileRefs(oldName, newName string) (int, error)
	Delete(id string) error
}

// History reads saved workflow revisions.
type History interface {
	Versions(id string) []Version
	VersionGraph(id string, version int) (workflowgraph.Graph, error)
}
