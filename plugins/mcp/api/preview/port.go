package previewtypes

import (
	"context"
	"time"

	"github.com/cocofhu/grasp/kernel/i18n"
	mcpmsg "github.com/cocofhu/grasp/plugins/mcp/messages"
)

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

// AttachedListenerError reports a preview listener that still runs inside an
// Agent terminal and so ends with the Agent turn.
type AttachedListenerError struct {
	Port, PID int
	// Cwd and Cmd are shell-quoted; empty when unreadable.
	Cwd, Cmd string
}

func (e *AttachedListenerError) Error() string { return e.Text(i18n.Default) }

// Text renders the error in language l.
func (e *AttachedListenerError) Text(l i18n.Tag) string {
	cwd, cmd := e.Cwd, e.Cmd
	if cwd == "" {
		cwd = i18n.Text(l, mcpmsg.McpWorkdirPlaceholder, nil)
	}
	if cmd == "" {
		cmd = i18n.Text(l, mcpmsg.McpCommandPlaceholder, nil)
	}
	return i18n.Text(l, mcpmsg.McpPreviewAttached, i18n.Args{"Port": e.Port, "PID": e.PID, "Dir": cwd, "Cmd": cmd})
}

// Addresses binds and displays registered app entries on the current Runner.
type Addresses interface {
	Bind(ctx context.Context, rec *PreviewPort, previous PreviewPort, path string) (entry string, degraded bool, err error)
	DirectURL(ctx context.Context, rec PreviewPort) string
}

// Desktop optionally puts a registered app port on the sandbox desktop
// (the VNC screen the Agent's browser also drives) after set_preview.
type Desktop interface {
	ShowPreviewOnDesktop(sandboxName string, port int, entry string)
}
