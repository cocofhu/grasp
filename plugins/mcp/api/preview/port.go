package previewtypes

import "time"

// PreviewMode selects a public preview URL or the remote VNC preview.
//
//grasp:enum
type PreviewMode string

const (
	PreviewModeUnset  PreviewMode = ""
	PreviewModeDirect PreviewMode = "direct"
	PreviewModeVNC    PreviewMode = "vnc"
)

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
	// Mode is "direct" for a registered public origin; empty/vnc otherwise.
	Mode PreviewMode `json:"mode,omitempty"`
	// DirectURL is the complete browser-facing URL on the isolated origin.
	DirectURL string `json:"directUrl,omitempty"`
	// Healthy is true when ProbeHTTPPort succeeded at registration time.
	// set_preview requires a healthy endpoint.
	Healthy bool `json:"healthy"`
	// KeepalivePID is the detached listener pid checked at registration (0 when unknown).
	KeepalivePID int       `json:"keepalivePid,omitempty"`
	RegisteredAt time.Time `json:"registeredAt"`
}
