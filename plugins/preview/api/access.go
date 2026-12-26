package api

import (
	"context"
	"net/url"

	previewtypes "github.com/cocofhu/grasp/plugins/mcp/api/preview"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
)

// Access reads and refreshes registrations for proxies and preview drawers.
type Access interface {
	ProbeRegisteredPort(ctx context.Context, rec previewtypes.PreviewPort) (string, bool)
	UpdatePreviewHealth(registrationID uint, healthy bool) error
	MatchHost(ctx context.Context, authority string) (string, bool)
	PreviewOrigin(ctx context.Context, authority string, rec previewtypes.PreviewPort) string
	StripPreviewMount(u *url.URL, sessionID string, port int) (string, bool)
	SandboxForSession(sessionID string) (string, bool)
	PreviewSandbox(sessionID string) (sandboxapi.PreviewBinding, bool)
	ConversationPreviewSession(sessionID, user string) (sandboxapi.PreviewBinding, bool)
}
