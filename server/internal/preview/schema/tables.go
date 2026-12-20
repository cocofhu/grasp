// Package schema defines the preview tables for a fresh installation.
package schema

import (
	"time"

	"github.com/cocofhu/grasp/internal/models"
)

// SessionPreviewPort records a preview keyed by its chat MCP namespace.
type SessionPreviewPort struct {
	ID        uint   `gorm:"primaryKey" json:"id"`
	SessionID string `gorm:"index:idx_preview_session,unique" json:"sessionId"`

	Kind        models.PreviewPortKind `gorm:"default:port" json:"kind"`
	Port        int                    `json:"port"`
	ExternalURL string                 `json:"externalUrl,omitempty"`
	Label       string                 `json:"label,omitempty"`
	ProxyURL    string                 `json:"proxyUrl"`
	SandboxName string                 `json:"-"`
	// Host is the resolved upstream base the proxy dials, e.g.
	// "http://172.17.0.5:9090". Persisting it decouples the proxy read-path from
	// the co-located sandbox manager so the preview proxy can later be split into
	// a standalone service that only reads the DB (or a control-plane API).
	Host    string `json:"-"`
	Healthy bool   `json:"healthy"`
	// InjectorPort is the published upstream when it differs from the app port.
	InjectorPort int `json:"-"`
	// ExposeStrategy records the resolved preview exposure strategy (direct / subdomain / none).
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

	Body      string                    `json:"body"`
	Selector  string                    `json:"selector,omitempty"`
	Port      int                       `json:"port,omitempty"`
	Images    []models.PromptImage      `gorm:"serializer:filejson" json:"images,omitempty"`
	Status    models.PreviewIssueStatus `json:"status"` // open | resolved
	CreatedAt time.Time                 `json:"createdAt"`
}

func Tables() []any { return []any{&SessionPreviewPort{}, &PreviewIssue{}} }
