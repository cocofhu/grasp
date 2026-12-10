package store

import (
	"time"

	"github.com/cocofhu/grasp/internal/workflow/api"
	workflowgraph "github.com/cocofhu/grasp/internal/workflowgraph/models"
)

// WorkflowDef is the editable workflow head. Graph/Name/Description always
// equal the WorkflowVersion row numbered Version (the latest save).
type WorkflowDef struct {
	Defaults    *workflowgraph.WorkflowDefaults `gorm:"serializer:json" json:"defaults,omitempty"`
	ID          string                          `gorm:"primaryKey" json:"id"`
	Name        string                          `gorm:"size:191;uniqueIndex:idx_wf_name" json:"name"`
	Description string                          `json:"description"`
	// Version is the latest saved WorkflowVersion number.
	Version int `json:"version"`
	// PublishedVersion is the version /v1 API runs execute; 0 = never published.
	PublishedVersion int  `gorm:"default:0" json:"publishedVersion"`
	NeedsRepo        bool `json:"needsRepo"`
	// ShowOnHome gates Home cards + Home workflow search.
	ShowOnHome bool                `json:"showOnHome"`
	Graph      workflowgraph.Graph `gorm:"serializer:json" json:"-"`
	CreatedAt  time.Time           `json:"-"`
	UpdatedAt  time.Time           `json:"updatedAt"`
	LastRunAt  *time.Time          `json:"lastRunAt,omitempty"`
}

// WorkflowVersion is one immutable saved revision of a workflow. Every save
// with changed content appends Version+1; publishing stamps PublishedAt.
type WorkflowVersion struct {
	ID          uint                `gorm:"primaryKey" json:"-"`
	WorkflowID  string              `gorm:"index;uniqueIndex:idx_wf_version" json:"workflowId"`
	Version     int                 `gorm:"uniqueIndex:idx_wf_version" json:"version"`
	Graph       workflowgraph.Graph `gorm:"serializer:json" json:"-"`
	Name        string              `json:"name"`
	Description string              `json:"description"`
	NodeCount   int                 `gorm:"default:0" json:"nodeCount"`
	// Source is save | restore | import.
	Source       api.VersionSource `json:"source"`
	RestoredFrom *int              `json:"restoredFrom,omitempty"`
	CreatedAt    time.Time         `json:"createdAt"`
	PublishedAt  *time.Time        `json:"publishedAt,omitempty"`
}
