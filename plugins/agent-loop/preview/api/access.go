package api

import (
	"context"

	previewtypes "github.com/cocofhu/grasp/plugins/mcp/api/preview"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
)

// Access reads and refreshes registrations for proxies and preview drawers.
type Access interface {
	ProbeRegisteredPort(ctx context.Context, rec previewtypes.PreviewPort) (string, bool)
	UpdatePreviewHealth(registrationID uint, healthy bool) error
	PreviewConnection(sandboxName string) (string, bool)
	SandboxForSession(sessionID string) (string, bool)
	PreviewSandbox(sessionID string) (sandboxapi.PreviewBinding, bool)
	ConversationPreviewSession(sessionID, user string) (sandboxapi.PreviewBinding, bool)
}
