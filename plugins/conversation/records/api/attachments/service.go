// Package attachments defines the file and delivery contracts needed by conversation consumers.
package attachments

import (
	"context"
	"io"
)

// Reader reads live artifacts and historical revisions.
type Reader interface {
	BySession(ctx context.Context, id string) ([]Artifact, error)
	GetByID(ctx context.Context, id string) (Artifact, bool, error)
	ListVersions(ctx context.Context, artifactID string) ([]Version, error)
	GetVersion(ctx context.Context, artifactID string, revision int) (Version, bool, error)
}

// Catalog checks artifact access and lists artifacts across sessions.
type Catalog interface {
	Reader
	AllPage(ctx context.Context, filter Filter, page, pageSize int) ([]Artifact, int64, error)
	AllPageBySession(ctx context.Context, filter Filter, page, pageSize int) ([]Artifact, int64, error)
	Owned(ctx context.Context, id, userID string) (bool, error)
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

// Listing resolves local records, ownership and session listings.
type Listing interface {
	GetRecord(ctx context.Context, sessionID, name string) (Artifact, bool, error)
	ArtifactSession(ctx context.Context, id string) (string, bool, error)
	List(ctx context.Context, sessionID string) ([]Info, error)
}

// ToolActions binds artifact changes to a verified assistant turn.
type ToolActions interface {
	PinArtifact(ctx context.Context, sessionID, token string, ref FileRef) error
	// Deprecated: use ShareManager.SetShare with the authenticated page user.
	ShareArtifact(ctx context.Context, sessionID, token, target string, ref FileRef, revoke bool) error
}

// ShareManager manages a version's direct grants for its authenticated owner.
type ShareManager interface {
	SetShare(ctx context.Context, user, sessionID, target string, ref FileRef, revoke bool) error
	ShareTargets(ctx context.Context, user, sessionID string, ref FileRef) ([]string, error)
}

// SessionReader checks local ownership, direct grants and explicit references.
type SessionReader interface {
	LocalArtifact(ctx context.Context, sessionID, file string) (bool, error)
	ReadablePage(ctx context.Context, sessionID string, query SessionQuery) ([]Artifact, string, error)
	CanGetArtifact(ctx context.Context, sessionID string, ref FileRef, byReference bool) error
	DescribeFile(ctx context.Context, ref FileRef) (Artifact, error)
	ReadableArtifacts(ctx context.Context, sessionID string) ([]Artifact, error)
	OpenSessionFile(ctx context.Context, sessionID string, ref FileRef) (File, error)
}

// Service groups artifact operations for callers that compose the module.
type Service interface {
	LookupContent(ctx context.Context, sessionID, name string) (string, bool, error)
	Catalog
	Writer
	Files
	Listing
	ToolActions
	ShareManager
	SessionReader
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
	SendUpload(ctx context.Context, sessionID string, in Registration, caption string) (ArtifactAttachment, error)
	SendExisting(ctx context.Context, sessionID string, ref FileRef, operation, caption string) (ArtifactAttachment, error)
}
