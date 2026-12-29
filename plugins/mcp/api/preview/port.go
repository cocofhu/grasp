package previewtypes

import "time"

// PreviewMode identifies registrations with a direct URL.
//
//grasp:enum
type PreviewMode string

const PreviewModeDirect PreviewMode = "direct"

// PreviewPort is a registered preview endpoint of a session (set_preview).
type PreviewPort struct {
	SessionID   string          `json:"sessionId"`
	Kind        PreviewPortKind `json:"kind,omitempty"`
	Port        int             `json:"port"`
	URL         string          `json:"url,omitempty"`
	Label       string          `json:"label,omitempty"`
	ProxyURL    string          `json:"proxyUrl"`
	SandboxName string          `json:"-"`
	// RegistrationID prevents an old probe from updating a later registration.
	RegistrationID uint `json:"-"`
	// ExposeStrategy is the persisted resolved preview exposure strategy (never "auto").
	ExposeStrategy string `json:"-"`
	// ExposeKey is the persisted opaque route key for inbound exposure strategies.
	ExposeKey string `json:"-"`
	// Mode is set only when a direct URL is available.
	Mode PreviewMode `json:"mode,omitempty"`
	// DirectURL is the complete browser-facing URL on the isolated origin.
	DirectURL string `json:"directUrl,omitempty"`
	// Healthy is true when ProbeHTTPPort succeeded at registration time.
	// set_preview requires a healthy endpoint.
	Healthy bool `json:"healthy"`
	// KeepalivePID records the listener checked at registration, not current health.
	KeepalivePID int       `json:"-"`
	RegisteredAt time.Time `json:"registeredAt"`
}
