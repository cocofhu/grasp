package api

import (
	"time"

	"github.com/cocofhu/grasp/internal/lang"
	previewtypes "github.com/cocofhu/grasp/internal/preview/types"
	"github.com/cocofhu/grasp/internal/prompts"
)

// PreviewMode selects direct HTTP access or the remote VNC preview.
//
//grasp:enum
type PreviewMode string

const (
	PreviewModeUnset  PreviewMode = ""
	PreviewModeDirect PreviewMode = "direct"
	PreviewModeVNC    PreviewMode = "vnc"
)

// PreviewPort is a registered preview endpoint of an Agent node (set_preview).
type PreviewPort struct {
	RunID       string                       `json:"runId"`
	NodeID      string                       `json:"nodeId"`
	Kind        previewtypes.PreviewPortKind `json:"kind,omitempty"`
	Port        int                          `json:"port"`
	URL         string                       `json:"url,omitempty"`
	Label       string                       `json:"label,omitempty"`
	ProxyURL    string                       `json:"proxyUrl"`
	SandboxName string                       `json:"-"`
	// Host is the resolved upstream base the proxy dials (e.g.
	// "http://172.17.0.5:9090"), persisted so the proxy needn't re-resolve the
	// container IP through the sandbox manager on every request.
	Host string `json:"-"`
	// InjectorPort is the published upstream when it differs from the app port.
	InjectorPort int `json:"-"`
	// ExposeStrategy is the persisted resolved preview exposure strategy (never "auto").
	ExposeStrategy string `json:"-"`
	// ExposeKey is the persisted opaque route key for inbound exposure strategies.
	ExposeKey string `json:"-"`
	// Mode is "direct" for an IP-direct preview; empty/vnc otherwise.
	Mode PreviewMode `json:"mode,omitempty"`
	// DirectURL is the browser-facing http://IP:port/ when Mode=direct.
	DirectURL string `json:"directUrl,omitempty"`
	// Healthy is true when ProbeHTTPPort succeeded at registration time.
	// set_preview only succeeds when Healthy; HasHealthyPreview gates
	// production-phase completion / early park into review.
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

func (e *AttachedListenerError) Error() string { return e.Text(lang.Default) }

// Text renders the error in language l.
func (e *AttachedListenerError) Text(l lang.Tag) string {
	cwd, cmd := e.Cwd, e.Cmd
	if cwd == "" {
		cwd = prompts.Text(l, prompts.McpWorkdirPlaceholder, nil)
	}
	if cmd == "" {
		cmd = prompts.Text(l, prompts.McpCommandPlaceholder, nil)
	}
	return prompts.Text(l, prompts.McpPreviewAttached, prompts.Args{"Port": e.Port, "PID": e.PID, "Dir": cwd, "Cmd": cmd})
}

// Results of `preview-inject.sh set-upstream` (see InjectSwitch).
const (
	InjectSwitched    = "ok"
	InjectReset       = "reset"
	InjectBusy        = "busy"
	InjectNoListen    = "nolisten"
	InjectDenied      = "denied"
	InjectUnsupported = "unsupported"
)

// InjectSwitch is the outcome of pointing the sandbox's preview injector at
// an app port. PreviewPort is the sandbox's public PREVIEW_PORT (0 = unknown).
type InjectSwitch struct {
	Result      string
	PreviewPort int
}
