package ports

import (
	"context"
	"net/http"
	"time"

	"github.com/cocofhu/grasp/plugins/agent-loop/browser"
	"github.com/cocofhu/grasp/plugins/agent/opencodecatalog"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	installationapi "github.com/cocofhu/grasp/plugins/identity/installation/api"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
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
	ActivePreview(sessionID string) (mcp.PreviewPort, bool)
	InstallToolScope(string, mcp.ToolScope, []string) mcp.ToolScope
	AuthorizeSession(sessionID string, token string) bool
	PreviewByExposeKey(key string) (mcp.PreviewPort, bool)
	ReleaseSession(sessionID string, reason string)
	LookupAttached(ctx context.Context, sessionID string, token string, refID string) (chatref.Attached, error)
	ServeSessionHTTP(w http.ResponseWriter, r *http.Request, sessionID string, token string)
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

// Installation reads and updates the installation profile and usage summary.
type Installation interface {
	TokenBreakdown() installationapi.TokenBreakdown
	Update(installationapi.InstallationPatch) (installationapi.Profile, error)
	Installation() (installationapi.Profile, error)
}
