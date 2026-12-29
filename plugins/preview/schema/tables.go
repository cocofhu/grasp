// Package schema defines the preview tables for a fresh installation.
package schema

import (
	"time"

	previewtypes "github.com/cocofhu/grasp/plugins/mcp/api/preview"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

// SessionPreviewPort records a preview keyed by its chat MCP namespace.
type SessionPreviewPort struct {
	ID        uint   `gorm:"primaryKey" json:"id"`
	SessionID string `gorm:"index:idx_preview_session,unique" json:"sessionId"`

	Kind        previewtypes.PreviewPortKind `gorm:"default:port" json:"kind"`
	Port        int                          `json:"port"`
	ExternalURL string                       `json:"externalUrl,omitempty"`
	Label       string                       `json:"label,omitempty"`
	ProxyURL    string                       `json:"proxyUrl"`
	SandboxName string                       `json:"-"`
	Healthy     bool                         `json:"healthy"`
	// ExposeStrategy records the resolved preview exposure strategy (subdomain or none).
	ExposeStrategy string `json:"-"`
	// ExposeKey is the unique opaque route key for inbound strategies (NULL when unused).
	ExposeKey *string `gorm:"size:191;uniqueIndex:idx_preview_expose_key" json:"-"`
	// KeepalivePID is the detached listener pid checked by DetachedListener
	// during registration.
	KeepalivePID int       `json:"keepalivePid,omitempty"`
	RegisteredAt time.Time `json:"registeredAt"`
}

// PreviewIssue stores user feedback for a conversation. Selector, port and
// screenshots are optional context captured from a preview.
type PreviewIssue struct {
	ID        string `gorm:"primaryKey" json:"id"`
	SessionID string `gorm:"index" json:"sessionId"`

	Body      string                          `json:"body"`
	Selector  string                          `json:"selector,omitempty"`
	Port      int                             `json:"port,omitempty"`
	Images    []blob.PromptImage              `gorm:"serializer:filejson" json:"images,omitempty"`
	Status    previewtypes.PreviewIssueStatus `json:"status"` // open | resolved
	CreatedAt time.Time                       `json:"createdAt"`
}

func Tables() []any {
	return []any{&SessionPreviewPort{}, &PreviewIssue{}, &PreviewShot{}, &PreviewPolicy{}, &PreviewShotCleanup{}, &PreviewAccessGrant{}}
}

// PreviewShot links a private image set to a single registration.
type PreviewShot struct {
	RegistrationID uint   `gorm:"primaryKey;autoIncrement:false"`
	ProjectID      string `gorm:"size:36;index"`
	Attempt        string `gorm:"size:36"`
	Version        string `gorm:"size:36"`
	LeaseUntil     int64
	Failed         bool
	TakenAt        int64
	Files          []blob.Ref `gorm:"serializer:json"`
}

// PreviewPolicy persists an explicit opt-out across re-registration.
type PreviewPolicy struct {
	ProjectID string `gorm:"size:36;primaryKey"`
	Disabled  bool
}

// PreviewShotCleanup tracks an uncommitted upload or a retired thumbnail.
type PreviewShotCleanup struct {
	FileID      string `gorm:"size:64;primaryKey"`
	ProjectID   string `gorm:"size:36;index"`
	DeleteAfter int64  `gorm:"index"`
}

// PreviewAccessGrant scopes an opaque browser cookie to one registration
// and a live installation login. Only digests are stored.
type PreviewAccessGrant struct {
	Digest         string `gorm:"size:64;primaryKey"`
	RegistrationID uint   `gorm:"index"`
	LoginID        string `gorm:"size:64"`
	ExpiresAt      int64  `gorm:"index"`
}
