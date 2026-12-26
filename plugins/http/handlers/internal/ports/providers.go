package ports

import (
	"context"
	"net/http"
	"time"

	"github.com/cocofhu/grasp/plugins/agent/opencodecatalog"
	installationapi "github.com/cocofhu/grasp/plugins/identity/installation/api"
)

// RuntimeBundles serves gateway-requested runtime bundles.
type RuntimeBundles interface {
	ServeHTTP(w http.ResponseWriter, r *http.Request, idParam string)
}

// MCP authorizes and serves scoped tool calls.
type MCP interface {
	AuthorizeSession(sessionID string, token string) bool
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
