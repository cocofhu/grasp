package attachments

import (
	"errors"
	"io"
	"time"
)

// Filter lists the authenticated owner's artifacts, optionally from one session.
type Filter struct {
	UserID    string
	SessionID string
	Q         string
}

// Artifact describes a readable revision of a stored artifact.
type Artifact struct {
	Local      bool   `json:"local,omitempty"`
	Ref        string `json:"ref,omitempty"`
	Shared     bool   `json:"shared,omitempty"`
	Referenced bool   `json:"referenced,omitempty"`
	ID         string `json:"id"`

	Name         string    `json:"name"`
	Kind         string    `json:"kind"`
	SizeBytes    int       `json:"sizeBytes"`
	Content      string    `json:"-"`
	MimeType     string    `json:"mimeType,omitempty"`
	SHA256       string    `json:"sha256,omitempty"`
	SessionID    string    `json:"sessionId"`
	PrivateFile  bool      `json:"-"`
	PathRef      string    `json:"-"`
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
	Revision     int       `json:"revision"`
	SessionTitle string    `json:"sessionTitle,omitempty"`
}

// Version describes a superseded revision of a stored artifact.
type Version struct {
	ID         uint   `json:"-"`
	ArtifactID string `json:"artifactId"`
	SessionID  string `json:"sessionId"`

	Revision  int       `json:"revision"`
	Kind      string    `json:"kind"`
	SizeBytes int       `json:"sizeBytes"`
	Content   string    `json:"-"`
	MimeType  string    `json:"mimeType,omitempty"`
	SHA256    string    `json:"sha256,omitempty"`
	PathRef   string    `json:"-"`
	CreatedAt time.Time `json:"createdAt"`
}

// Attachment identifies the exact artifact revision attached to a turn.
type Attachment struct {
	DeliveryID string `json:"deliveryId,omitempty"`
	ArtifactID string `json:"artifactId"`
	Revision   int    `json:"revision"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	MimeType   string `json:"mimeType,omitempty"`
	SizeBytes  int    `json:"sizeBytes"`
	Caption    string `json:"caption,omitempty"`
}

func (f Attachment) Model() ArtifactAttachment {
	return ArtifactAttachment{
		DeliveryID: f.DeliveryID, ArtifactID: f.ArtifactID, Revision: f.Revision, Name: f.Name, Kind: ArtifactKind(f.Kind),
		MimeType: f.MimeType, SizeBytes: f.SizeBytes, Caption: f.Caption,
	}
}

// FileRef selects an artifact by ID. Revision zero selects the current revision.
type FileRef struct {
	ID       string `json:"artifactId"`
	Revision int    `json:"revision,omitempty"`
}

// File contains a stream and its metadata. The caller closes the stream.
type File struct {
	Artifact Artifact
	Reader   io.ReadSeekCloser
	MimeType string
	SHA256   string
}

var ErrInvalidQuery = errors.New("invalid artifact list query")

// SessionQuery selects a page after the caller's access has been checked.
type SessionQuery struct {
	Q, Cursor         string
	Source            ArtifactSourceFilter
	Limit             int
	Restricted        bool
	IncludeReferences bool
}

// ArtifactSourceFilter selects one of the independent origins of a version.
//
//grasp:enum
type ArtifactSourceFilter string

const (
	SourceAll        ArtifactSourceFilter = ""
	SourceLocal      ArtifactSourceFilter = "local"
	SourceShared     ArtifactSourceFilter = "shared"
	SourceReferenced ArtifactSourceFilter = "referenced"
)

// Info is a per-session artifact listing entry.
type Info struct {
	Local      bool   `json:"local,omitempty"`
	Ref        string `json:"ref,omitempty"`
	Shared     bool   `json:"shared,omitempty"`
	Referenced bool   `json:"referenced,omitempty"`
	ID         string `json:"id"`
	Revision   int    `json:"revision"`
	Name       string `json:"name"`
	Size       int    `json:"size"`
	SessionID  string `json:"sessionId,omitempty"`
	Kind       string `json:"kind,omitempty"`
	Note       string `json:"note,omitempty"`
}

// Info projects the catalog fields used by list_artifacts without including file data.
func (a Artifact) Info() Info {
	return Info{ID: a.ID, Revision: a.Revision, Name: a.Name, Kind: a.Kind, SessionID: a.SessionID, Size: a.SizeBytes,
		Local: a.Local, Shared: a.Shared, Referenced: a.Referenced, Ref: a.Ref}
}
