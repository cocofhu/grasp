package ports

import (
	"context"
	"net/http"
	"time"

	"github.com/cocofhu/grasp/internal/browser"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/opencodecatalog"
	workspaceapi "github.com/cocofhu/grasp/internal/workspace/api"
)

// Browser connects HTTP preview requests to a sandbox browser.
type Browser interface {
	AudioWebSocketURL(ctx context.Context, sandboxName string, sandboxIP string) (string, error)
	OpenInSandbox(ctx context.Context, sandboxName string, sandboxIP string, targetURL string) (*browser.Session, error)
}

// RuntimeBundles serves gateway-requested runtime bundles.
type RuntimeBundles interface {
	ServeHTTP(w http.ResponseWriter, r *http.Request, idParam string)
}

// MCP authorizes scoped tool calls and resolves preview resources.
type MCP interface {
	ActivePreview(runID string, nodeID string) (mcp.PreviewPort, bool)
	AddScopeSource(src mcp.ScopeSource)
	AuthorizeRun(runID string, token string) bool
	PreviewByExposeKey(key string) (mcp.PreviewPort, bool)
	PreviewProxyHardening() bool
	ReleaseRun(runID string, reason string)
	ResolveArtifactReference(runID string, token string, refID string) (string, int, error)
	ServeRunHTTP(w http.ResponseWriter, r *http.Request, runID string, token string)
}

// OpenCodeCatalog reads the model picker providers and their models.
type OpenCodeCatalog interface {
	Models(ctx context.Context, providerID string) ([]opencodecatalog.Model, error)
	Providers(ctx context.Context) ([]opencodecatalog.Provider, time.Time, error)
}

// Shutdown reports the HTTP drain state and remaining grace period.
type Shutdown interface {
	GraceRemainingSeconds() int
	IsDraining() bool
}

// Workspace reads and updates the workspace view and usage summary.
type Workspace interface {
	TokenBreakdown() workspaceapi.TokenBreakdown
	Update(workspaceapi.WorkspacePatch) (workspaceapi.Profile, error)
	WorkflowCount() int64
	Workspace() (workspaceapi.Profile, error)
}
