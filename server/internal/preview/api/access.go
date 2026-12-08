package api

import (
	"context"

	"github.com/cocofhu/grasp/internal/lang"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
)

// Access reads and refreshes registrations for proxies and preview drawers.
type Access interface {
	GetPreviewPort(runID, nodeID string, port int) (*PreviewPort, bool)
	ProbeRegisteredPort(ctx context.Context, rec PreviewPort) (string, bool)
	UpdatePreviewHealth(runID, nodeID string, port int, healthy bool) error
	UpdatePreviewHost(runID, nodeID string, port int, host string) error
	PreviewConnection(sandboxName string) (string, bool)
	SandboxForRunNode(runID, nodeID string) (string, bool)
	PreviewSandbox(runID, nodeID string) (sandboxapi.PreviewBinding, bool)
	SoloPreviewSession(runID, user string) (sandboxapi.PreviewBinding, bool)
	SandboxAgentLanguage(solo bool, threadID, runID, nodeID string) lang.Tag
}
