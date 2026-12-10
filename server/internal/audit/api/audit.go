// Package api defines audit recording and query contracts.
package api

import "time"

// Actor is the attributed operator for an event.
type Actor struct {
	Username       string
	Unattributable bool
}

// Record is an append-only audit event input. The module derives attribution
// and run or node association when the caller omits them.
type Record struct {
	Actor        Actor
	CallerKind   string
	Action       string
	ResourceType string
	ResourceID   string
	RunID        string
	NodeID       string
	Outcome      string
	Summary      string
	Payload      map[string]any
	OccurredAt   time.Time
}

// Event is the masked audit projection. Its field order follows the existing
// JSON attachment format.
type Event struct {
	Action         string         `json:"action"`
	Actor          string         `json:"actor"`
	CallerKind     string         `json:"callerKind"`
	ID             string         `json:"id"`
	NodeID         string         `json:"nodeId"`
	OccurredAt     time.Time      `json:"occurredAt"`
	Outcome        string         `json:"outcome"`
	Payload        map[string]any `json:"payload"`
	Resource       string         `json:"resource"`
	ResourceID     string         `json:"resourceId"`
	ResourceType   string         `json:"resourceType"`
	RunID          string         `json:"runId"`
	Summary        string         `json:"summary"`
	Unattributable bool           `json:"unattributable"`
}

// Recorder appends audit events and reports persistence errors through logging.
type Recorder interface{ Record(Record) }

// Reader provides pagination, aggregates, filters and exports over audit events.
type Reader interface {
	ListPage(Filter) ([]Event, int64, error)
	CountStats(Filter) (Stats, error)
	ListAllMatching(Filter, int) ([]Event, error)
	ListFacets(Filter) (Facets, error)
}

// Service supports query and recording for an audit export.
type Service interface {
	Reader
	Recorder
}

// Filter holds query filters for audit listing/export.
type Filter struct {
	From       *time.Time
	To         *time.Time
	Actor      string // exact actor username
	CallerKind string // member | apikey | system | external
	Action     string // exact or prefix (e.g. "workflow" matches workflow.*)
	Resource   string // substring match on resource_type, resource_id, or summary
	RunID      string // first-class run association
	NodeID     string // first-class node association
	Search     string // substring on summary / resource / action
	Page       int
	PageSize   int
}

// Stats holds aggregate counts for the current filter (not just the page).
type Stats struct {
	Total int64 `json:"total"`
	MCP   int64 `json:"mcp"`
	Fail  int64 `json:"fail"`
}

// FacetResource is one distinct resource option for dropdowns.
type FacetResource struct {
	ResourceType string `json:"resourceType"`
	ResourceID   string `json:"resourceId"`
	Resource     string `json:"resource"`
}

// FacetRun is a readable Run option for filtering by Run. Failed and MCP
// say whether the Run has failed events and MCP calls in the filter.
type FacetRun struct {
	RunID  string `json:"runId"`
	Label  string `json:"label"`
	Failed bool   `json:"failed"`
	MCP    bool   `json:"mcp"`
}

// FacetNode is a node option scoped to a selected Run.
type FacetNode struct {
	NodeID string `json:"nodeId"`
	Label  string `json:"label"`
}

// Facets holds Run / node / resource options for the dual-mode audit UI.
// Action-namespace cascade is intentionally removed.
type Facets struct {
	Runs      []FacetRun      `json:"runs"`
	Nodes     []FacetNode     `json:"nodes"`
	Resources []FacetResource `json:"resources"`
}
