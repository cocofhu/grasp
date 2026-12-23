// Package handlers binds the application services to HTTP and WebSocket routes.
package handlers

import (
	"context"
	"sync"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/kernel/lifecycle"
	previewapi "github.com/cocofhu/grasp/plugins/agent-loop/preview/api"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	credentialapi "github.com/cocofhu/grasp/plugins/agent/credentials/api"
	deviceapi "github.com/cocofhu/grasp/plugins/agent/credentials/api/device"
	modelconfigapi "github.com/cocofhu/grasp/plugins/agent/modelconfig/api"
	onboardingapi "github.com/cocofhu/grasp/plugins/agent/onboarding/api"
	notificationapi "github.com/cocofhu/grasp/plugins/conversation/notification/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	reportinghttp "github.com/cocofhu/grasp/plugins/conversation/reporting/httpapi"
	"github.com/cocofhu/grasp/plugins/http/handlers/internal/ports"
	"github.com/cocofhu/grasp/plugins/http/mount"
	identityapi "github.com/cocofhu/grasp/plugins/identity/accounts/api"
	auditapi "github.com/cocofhu/grasp/plugins/identity/audit/api"
	installationapi "github.com/cocofhu/grasp/plugins/identity/installation/api"
	shareapi "github.com/cocofhu/grasp/plugins/identity/share/api"
	previewexposeapi "github.com/cocofhu/grasp/plugins/preview-expose/api"
	repositoryapi "github.com/cocofhu/grasp/plugins/projects/repositories/api"
	projectapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	changesapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes"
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
	Arts             attachments.Service
	Agents           agentapi.Profiles
	AgentWorkspace   agentapi.Workspace
	SharedAgent      agentapi.SharedSettings
	Dash             reportinghttp.Dashboard
	Sbx              ports.Sandbox
	Changes          changesapi.Reader
	MCP              ports.MCP
	Repositories     repositoryapi.Repositories
	Conversation     ports.Conversation
	ConversationRefs chatref.ReferenceSearcher
	Preview          previewapi.Access
	PageHarness      *mount.PageHarness

	Issues              previewapi.Feedback
	Notifications       notificationapi.Service
	Settings            installationapi.Settings
	Shutdown            ports.Shutdown
	Auth                ports.Authentication
	Browser             ports.Browser
	Audit               auditapi.Service
	Credentials         credentialapi.Management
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
	// WebEnabled records the Web plugin installation, independent of framing policy and files on disk.
	WebEnabled bool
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
	tickers         lifecycle.Tickers
}

// Start opens the lifecycle for HTTP connection and subscription timers.
func (h *Handlers) Start() { h.tickers.Start() }

// Stop releases HTTP timers after the server drains its requests.
func (h *Handlers) Stop() { h.tickers.Stop() }

func (h *Handlers) WorkspaceFrameAncestors() []string { return h.FrameAncestors }
