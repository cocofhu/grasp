package api

import (
	"context"

	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
)

// Access reads and refreshes registrations for proxies and preview drawers.
type Access interface {
	ProbeRegisteredPort(ctx context.Context, rec PreviewPort) (string, bool)
	UpdatePreviewHealth(sessionID string, port int, healthy bool) error
	UpdatePreviewHost(sessionID string, port int, host string) error
	PreviewConnection(sandboxName string) (string, bool)
	SandboxForSession(sessionID string) (string, bool)
	PreviewSandbox(sessionID string) (sandboxapi.PreviewBinding, bool)
	ConversationPreviewSession(sessionID, user string) (sandboxapi.PreviewBinding, bool)
}
