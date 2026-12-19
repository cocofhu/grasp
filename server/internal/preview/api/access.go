package api

import (
	"context"

	"github.com/cocofhu/grasp/internal/sandbox/api/previewbinding"
)

// Access reads and refreshes registrations for proxies and preview drawers.
type Access interface {
	GetPreviewPort(sessionID string, port int) (*PreviewPort, bool)
	ProbeRegisteredPort(ctx context.Context, rec PreviewPort) (string, bool)
	UpdatePreviewHealth(sessionID string, port int, healthy bool) error
	UpdatePreviewHost(sessionID string, port int, host string) error
	PreviewConnection(sandboxName string) (string, bool)
	SandboxForSession(sessionID string) (string, bool)
	PreviewSandbox(sessionID string) (previewbinding.Binding, bool)
	ConversationPreviewSession(sessionID, user string) (previewbinding.Binding, bool)
}
