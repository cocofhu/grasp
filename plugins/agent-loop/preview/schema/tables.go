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

func Tables() []any { return []any{&SessionPreviewPort{}, &PreviewIssue{}} }
