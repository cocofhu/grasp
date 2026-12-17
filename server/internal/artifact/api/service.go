// Package api defines the Artifact module's contracts and data transfer types.
package api

import (
	"context"
	"io"
)

// Reader reads live artifacts and historical revisions.
type Reader interface {
	GetRecord(ctx context.Context, runID, name string) (Artifact, bool)
	Get(ctx context.Context, runID, name string) (string, bool)
	ByRun(ctx context.Context, runID string) []Artifact
	ByRunWithContent(ctx context.Context, runID string) []Artifact
	BySession(ctx context.Context, id string) []Artifact
	GetByID(ctx context.Context, id string) (Artifact, bool)
	ListVersions(ctx context.Context, artifactID string) []Version
	GetVersion(ctx context.Context, artifactID string, revision int) (Version, bool)
}

// Catalog lists artifacts across runs and summarizes the catalog.
type Catalog interface {
	AllPage(ctx context.Context, filter Filter, page, pageSize int) ([]Artifact, int64)
	AllPageByRun(ctx context.Context, filter Filter, page, pageSize int) ([]Artifact, int64)
	Tree(ctx context.Context) (Tree, error)
}

// Writer creates and removes artifacts and their revisions.
type Writer interface {
	Save(ctx context.Context, runID, nodeID, name, kind, content string) (string, error)
	SaveFile(ctx context.Context, runID, nodeID, name, sessionID string, reader io.Reader) (Artifact, error)
	Delete(ctx context.Context, runID, name string) error
	DeleteByID(ctx context.Context, id string) error
	DeleteForRuns(ctx context.Context, runIDs ...string) error
}

// Files opens a seekable stream for an artifact revision.
type Files interface {
	OpenFile(ctx context.Context, ref FileRef) (File, error)
}

// Listing exposes the per-run metadata needed by the MCP store adapter.
type Listing interface {
	Stamps(ctx context.Context, runID string) []Stamp
	List(ctx context.Context, runID string) []Info
}

// Service groups artifact operations for callers that compose the module.
type Service interface {
	LookupContent(ctx context.Context, runID, name string) (string, bool, error)
	Reader
	Catalog
	Writer
	Files
	Listing
}

// Delivery imports and attaches a revision to its originating turn.
type Delivery interface {
	Import(ctx context.Context, runID, nodeID, path, name string) (Attachment, error)
	SendFile(ctx context.Context, runID, nodeID, path, name, caption string) (Attachment, error)
	SendExisting(ctx context.Context, runID, nodeID, id string, revision int, caption string) (Attachment, error)
}
