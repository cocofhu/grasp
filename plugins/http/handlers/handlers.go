// Package handlers binds the application services to HTTP and WebSocket routes.
package handlers

import (
	"context"
	"sync"

	"github.com/gin-gonic/gin"

	artifactapi "github.com/cocofhu/grasp/internal/conversationwire/artifact/api"
	deviceapi "github.com/cocofhu/grasp/plugins/agent/credentials/api/device"
	"github.com/cocofhu/grasp/plugins/http/handlers/internal/ports"
	"github.com/cocofhu/grasp/internal/plugin"
	previewapi "github.com/cocofhu/grasp/plugins/agent-loop/preview/api"
	previewexposeapi "github.com/cocofhu/grasp/internal/previewexpose/api"
	projectapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	reportinghttp "github.com/cocofhu/grasp/plugins/conversation/reporting/httpapi"
	repositoryapi "github.com/cocofhu/grasp/plugins/projects/repositories/api"
	shareapi "github.com/cocofhu/grasp/plugins/identity/share/api"
	"github.com/cocofhu/grasp/internal/shutdown"
	changesapi "github.com/cocofhu/grasp/internal/worktree/api"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	modelconfigapi "github.com/cocofhu/grasp/plugins/agent/modelconfig/api"
	onboardingapi "github.com/cocofhu/grasp/plugins/agent/onboarding/api"
	notificationapi "github.com/cocofhu/grasp/plugins/conversation/notification/api"
	identityapi "github.com/cocofhu/grasp/plugins/identity/accounts/api"
	auditapi "github.com/cocofhu/grasp/plugins/identity/audit/api"
	installationapi "github.com/cocofhu/grasp/plugins/identity/installation/api"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

// ProjectRoutes adds route registration at the HTTP boundary. Applications
// that only resolve workspaces depend on the transport-neutral service.
type ProjectRoutes interface {
	projectapi.Service
	Register(gin.IRoutes, func(*gin.Context) (string, bool), func(*gin.Context, error))
}

// Handlers bundles dependencies for route handlers.
type Handlers struct {
	Ping             func(context.Context) error
	Projects         ProjectRoutes
	Maintenance      func(context.Context, bool) (map[string]any, error)
	Installation     ports.Installation
	Reporting        reportinghttp.TokenStats
	Arts             artifactapi.Service
	Agents           agentapi.Profiles
	AgentWorkspace   agentapi.Workspace
	SharedAgent      agentapi.SharedSettings
	Dash             reportinghttp.Dashboard
	Sbx              ports.Sandbox
	Changes          changesapi.Reader
	Plugins          *plugin.Host // the router serves the routes the selected plugins register
	MCP              ports.MCP
	Repositories     repositoryapi.Repositories
	Conversation     ports.Conversation
	ConversationRefs ports.ConversationReferences
	Preview          previewapi.Access
	PageHarness      PageHarness

	Issues              previewapi.Feedback
	Notifications       notificationapi.Service
	Settings            installationapi.Settings
	Shutdown            ports.Shutdown
	Auth                ports.Authentication
	Browser             ports.Browser
	Audit               auditapi.Service
	Credentials         ports.Credentials
	GitHubDevice        deviceapi.GitHubDeviceFlow
	CodexDevice         deviceapi.CodexDeviceFlow
	ModelConnections    modelconfigapi.Connections
	ModelConfigurations modelconfigapi.Configurations
	Onboarding          onboardingapi.Onboarding
	// Embed backs the preview-page chat drawer (tickets + bearer sessions).
	Embed shareapi.Embedding
	// PublicAdvertise is the browser-facing base for preview links.
	PublicAdvertise string
	// PreviewExpose maps gateway connections to browser preview exposure strategies.
	PreviewExpose previewexposeapi.Selector
	// FrameAncestors are the origins allowed to embed application pages.
	FrameAncestors []string
	SSHKeys        identityapi.SSHKeys
	// SSHGateway is nil when the SSH gateway is disabled.
	SSHGateway *SSHGatewayInfo
	// CanViewAudit optionally overrides the default audit ACL
	// (is_admin OR authenticated user who can UpdateInstallation). Tests use this
	// to simulate a read-only member denial while production keeps the hook nil.
	CanViewAudit func(username string) bool
	// InjectBundles serves ConfigHome .tgz for gateway SANDBOX_INJECT (no session auth).
	InjectBundles ports.RuntimeBundles
	// Blobs serves externalized attachment bytes (GET /api/blobs/:id).
	Blobs blob.Store
	// OpenCodeCatalog backs the OpenCode provider / model pickers. Nil disables
	// the endpoints, leaving the UI on hand-typed ids.
	OpenCodeCatalog ports.OpenCodeCatalog
	doctorMu        sync.Mutex
	doctorSessions  map[string]doctorArtifactSession
	doctorScopeOnce sync.Once
	tickers         shutdown.Tickers
}

// Start opens the lifecycle for HTTP connection and subscription timers.
func (h *Handlers) Start() { h.tickers.Start() }

// Stop releases HTTP timers after the server drains its requests.
func (h *Handlers) Stop() { h.tickers.Stop() }

func (h *Handlers) WorkspaceFrameAncestors() []string { return h.FrameAncestors }
