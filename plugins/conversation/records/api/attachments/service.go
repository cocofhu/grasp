// Package attachments defines the file and delivery contracts needed by conversation consumers.
package attachments

import (
	"context"
	"io"
)

// Reader reads live artifacts and historical revisions.
type Reader interface {
	GetRecord(ctx context.Context, sessionID, name string) (Artifact, bool, error)
	BySession(ctx context.Context, id string) ([]Artifact, error)
	GetByID(ctx context.Context, id string) (Artifact, bool, error)
	ListVersions(ctx context.Context, artifactID string) ([]Version, error)
	GetVersion(ctx context.Context, artifactID string, revision int) (Version, bool, error)
}

// Catalog lists artifacts across sessions and summarizes the catalog.
type Catalog interface {
	AllPage(ctx context.Context, filter Filter, page, pageSize int) ([]Artifact, int64, error)
	AllPageBySession(ctx context.Context, filter Filter, page, pageSize int) ([]Artifact, int64, error)
	Owned(ctx context.Context, id, userID string) (bool, error)
	ArtifactSession(ctx context.Context, id string) (string, bool, error)
}

// Writer creates and removes artifacts and their revisions.
type Writer interface {
	Save(ctx context.Context, sessionID, name, kind, content string) (string, error)
	SaveFile(ctx context.Context, sessionID, name string, reader io.Reader) (Artifact, error)
	Delete(ctx context.Context, sessionID, name string) error
	DeleteByID(ctx context.Context, id string) error
	DeleteForSessions(ctx context.Context, sessionIDs ...string) error
}

// Files opens a seekable stream for an artifact revision.
type Files interface {
	OpenFile(ctx context.Context, ref FileRef) (File, error)
}

// Listing exposes the per-session metadata needed by the MCP store adapter.
type Listing interface {
	List(ctx context.Context, sessionID string) ([]Info, error)
}

// Service groups artifact operations for callers that compose the module.
type Service interface {
	ShareArtifact(ctx context.Context, sessionID, token, target string, ref FileRef, revoke bool) error
	SetShare(ctx context.Context, user, sessionID, target string, ref FileRef, revoke bool) error
	ShareTargets(ctx context.Context, user, sessionID string, ref FileRef) ([]string, error)
	ReadableArtifacts(ctx context.Context, sessionID string) ([]Artifact, error)
	OpenSessionFile(ctx context.Context, sessionID string, ref FileRef) (File, error)
	PinArtifact(ctx context.Context, sessionID, token string, ref FileRef) error
	LookupContent(ctx context.Context, sessionID, name string) (string, bool, error)
	Reader
	Catalog
	Writer
	Files
	Listing
}

// Registration carries the Runner's manifest and raw stream. Paths never cross
// the Runner boundary and neither the session nor the turn is a tool argument.
type Registration struct {
	OperationID, Name, SHA256 string
	Size                      int64
	Body                      io.Reader
}

// Delivery registers files and attaches selected revisions to their originating turn.
type Delivery interface {
	MaxFileBytes() int64
	Register(context.Context, string, Registration) (ArtifactAttachment, error)
	SendFile(ctx context.Context, sessionID, path, name, caption string) (ArtifactAttachment, error)
	SendExisting(ctx context.Context, sessionID, id string, revision int, caption string) (ArtifactAttachment, error)
}
