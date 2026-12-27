// Package schema defines the artifact tables for a fresh installation.
package schema

import (
	"time"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
)

// Artifact is owned by a single session.
type Artifact struct {
	ID string `gorm:"primaryKey" json:"id"`

	Name          string                   `json:"name"`
	Kind          attachments.ArtifactKind `json:"kind"`
	SizeBytes     int                      `json:"sizeBytes"`
	Content       string                   `gorm:"serializer:filetext" json:"-"`
	MimeType      string                   `json:"mimeType,omitempty"`
	SHA256        string                   `json:"sha256,omitempty"`
	SessionID     string                   `gorm:"index;size:191" json:"sessionId"`
	CreatorChatID string                   `gorm:"size:64" json:"-"`
	TurnID        string                   `gorm:"index;size:191" json:"-"`
	// Imported files require authenticated access to the owning session.
	PrivateFile bool      `json:"-"`
	PathRef     string    `gorm:"-" json:"-"`
	CreatedAt   time.Time `json:"createdAt"`
	// UpdatedAt bumps on every Save upsert so clients can detect external edits
	// (ETag / concurrency banners) without a content hash round-trip.
	UpdatedAt time.Time `json:"updatedAt"`
	// Revision counts same-name overwrites (1 on first write).
	Revision int `gorm:"not null;default:1" json:"revision"`
	// SessionTitle is populated by list queries using the session title (read-only).
	SessionTitle string `gorm:"->;-:migration;column:session_title" json:"sessionTitle,omitempty"`
}

// ArtifactVersion is a superseded Artifact.Content snapshot. One row per
// same-name overwrite; the live Artifact row is always the highest revision.
type ArtifactVersion struct {
	ID            uint   `gorm:"primaryKey" json:"-"`
	ArtifactID    string `gorm:"index:idx_artver_art_rev,priority:1" json:"artifactId"`
	SessionID     string `gorm:"index" json:"sessionId"`
	CreatorChatID string `gorm:"size:64" json:"-"`
	TurnID        string `gorm:"index;size:191" json:"-"`

	Revision  int                      `gorm:"index:idx_artver_art_rev,priority:2" json:"revision"`
	Kind      attachments.ArtifactKind `json:"kind"`
	SizeBytes int                      `json:"sizeBytes"`
	Content   string                   `gorm:"serializer:filetext" json:"-"`
	MimeType  string                   `json:"mimeType,omitempty"`
	SHA256    string                   `json:"sha256,omitempty"`
	PathRef   string                   `gorm:"-" json:"-"`
	// CreatedAt is when this version was superseded (the old row's UpdatedAt).
	CreatedAt time.Time `json:"createdAt"`
}

type ArtifactDelivery struct {
	ID string `gorm:"primaryKey;size:80" json:"id"`

	TurnID                         string `gorm:"index:idx_delivery_turn,priority:2;size:191" json:"-"`
	SessionID                      string `gorm:"index:idx_delivery_turn,priority:1;size:191" json:"-"`
	attachments.ArtifactAttachment `gorm:"embedded"`
	CreatedAt                      time.Time `json:"createdAt"`
}

// ArtifactRegistration identifies a single operation within the authorized turn.
// The receipt is immutable even when another operation replaces the live file.
type ArtifactRegistration struct {
	ID                             string `gorm:"primaryKey;size:64"`
	SessionID                      string `gorm:"index;size:191"`
	TurnID                         string `gorm:"size:191"`
	SHA256                         string `gorm:"size:64"`
	attachments.ArtifactAttachment `gorm:"embedded"`
}

// ArtifactShare grants a single recipient read access to one immutable version.
// Explicit references remain owned by the conversation that published them.
type ArtifactShare struct {
	TenantID        string `gorm:"primaryKey;size:32;not null;<-:create"`
	TargetSessionID string `gorm:"primaryKey;size:191;not null"`
	ArtifactID      string `gorm:"primaryKey;size:191;not null;index"`
	Revision        int    `gorm:"primaryKey;autoIncrement:false;not null"`
	SessionID       string `gorm:"size:191;index;not null"`
}

func Tables() []any {
	return []any{&Artifact{}, &ArtifactVersion{}, &ArtifactDelivery{}, &ArtifactRegistration{}, &ArtifactShare{}}
}
