package attachments

import (
	"io"
	"time"
)

// Filter lists the authenticated owner's artifacts, optionally from one session.
type Filter struct {
	UserID    string
	SessionID string
	Q         string
}

// Artifact describes the live revision of a stored artifact.
type Artifact struct {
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

// Info is a per-session artifact listing entry.
type Info struct {
	Shared     bool   `json:"shared,omitempty"`
	Referenced bool   `json:"referenced,omitempty"`
	ID         string `json:"id"`
	Revision   int    `json:"revision"`
	Name       string `json:"name"`
	Size       int    `json:"size"`
	Note       string `json:"note,omitempty"`
}
