package api

import (
	"context"
	"net/url"

	previewtypes "github.com/cocofhu/grasp/plugins/mcp/api/preview"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
)

// Access reads and refreshes registrations for proxies and preview drawers.
type Access interface {
	ActivePreview(sessionID string) (*previewtypes.PreviewPort, error)
	PreviewByExposeKey(key string) (*previewtypes.PreviewPort, error)
	ProbeRegisteredPort(ctx context.Context, rec previewtypes.PreviewPort) (string, bool)
	MatchHost(ctx context.Context, authority string) (string, bool)
	PreviewOrigin(ctx context.Context, authority string, rec previewtypes.PreviewPort) string
	StripPreviewMount(u *url.URL, sessionID string, port int) (string, bool)
	SandboxForSession(sessionID string) (string, bool)
	ConversationPreviewSession(sessionID, user string) (sandboxapi.PreviewBinding, bool)
}

// Desktop optionally puts a registered app port on the sandbox desktop
// (the VNC screen the Agent's browser also drives) after set_preview.
type Desktop interface {
	ShowPreviewOnDesktop(sandboxName string, port int, entry string)
}
