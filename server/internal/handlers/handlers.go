// Package handlers implements the REST + WS API binding services and the
// FSM engine to HTTP. Response shapes mirror the frontend types so the Vue
// app maps responses to its view models with minimal transformation.
package handlers

import (
	"context"
	"sync"

	"github.com/cocofhu/grasp/internal/sandboxops/resident"
	"github.com/cocofhu/grasp/internal/visitmodel"

	registryapi "github.com/cocofhu/grasp/internal/preview/api"

	runmodule "github.com/cocofhu/grasp/internal/run"

	workflowapi "github.com/cocofhu/grasp/internal/workflow/api"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"

	"github.com/cocofhu/grasp/internal/artifact/api"
	"github.com/cocofhu/grasp/internal/blob"
	"github.com/cocofhu/grasp/internal/browser"
	"github.com/cocofhu/grasp/internal/engine"
	identityapi "github.com/cocofhu/grasp/internal/identity/api"
	auth "github.com/cocofhu/grasp/internal/identity/httpapi"
	"github.com/cocofhu/grasp/internal/inbox"
	"github.com/cocofhu/grasp/internal/mcp"
	modelconfigapi "github.com/cocofhu/grasp/internal/modelconfig/api"
	notificationapi "github.com/cocofhu/grasp/internal/notification/api"
	onboardingapi "github.com/cocofhu/grasp/internal/onboarding/api"
	"github.com/cocofhu/grasp/internal/opencodecatalog"
	"github.com/cocofhu/grasp/internal/pagebridge"
	previewapi "github.com/cocofhu/grasp/internal/previewexpose/api"
	"github.com/cocofhu/grasp/internal/reporting"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/sandboxops"
	"github.com/cocofhu/grasp/internal/services"
	shareapi "github.com/cocofhu/grasp/internal/share/api"
	gateshare "github.com/cocofhu/grasp/internal/share/presentation"
	"github.com/cocofhu/grasp/internal/shutdown"
	solosession "github.com/cocofhu/grasp/internal/soloflow/session"
	workspaceapi "github.com/cocofhu/grasp/internal/workspace/api"
	changesapi "github.com/cocofhu/grasp/internal/workspacechanges/api"
)

type visitModelAccess interface {
	Get(runID, nodeID string, iteration int) (visitmodel.VisitModelChoice, error)
	Set(agent agentapi.Agent, runID, nodeID string, iteration int, configurationID, modelID, effort, serviceTier *string) (visitmodel.VisitModelChoice, error)
}

// Handlers bundles dependencies for route handlers.
type Handlers struct {
	Maintenance         func(context.Context, bool) (map[string]any, error)
	WF                  workflowapi.Catalog
	WorkflowEdit        workflowapi.Editor
	WorkflowHistory     workflowapi.History
	Workspace           *reporting.WorkspaceView
	Reporting           *reporting.Service
	Runs                *runmodule.Service
	Inbox               inbox.Reader
	VisitModels         visitModelAccess
	Arts                api.Service
	APIKeys             identityapi.WorkflowAPIKeys
	Agents              agentapi.Profiles
	AgentWorkspace      agentapi.Workspace
	SharedAgent         agentapi.SharedSettings
	Dash                *reporting.Dashboard
	Sbx                 *resident.Service
	SandboxGuest        sandboxops.GuestChat
	Changes             changesapi.Reader
	Eng                 *engine.Engine
	MCP                 *mcp.Host
	Solo                *solosession.SoloService
	Preview             registryapi.Access
	PreviewLanguage     registryapi.SandboxLanguage
	Issues              registryapi.Feedback
	Notifications       notificationapi.Service
	Settings            workspaceapi.Settings
	Shutdown            *shutdown.Coordinator
	Auth                *auth.HTTP
	Browser             *browser.Service
	Audit               auditService
	Credentials         *services.CredentialService
	GitHubDevice        *services.GitHubDeviceFlowService
	CodexDevice         *services.CodexDeviceFlowService
	ModelConnections    modelconfigapi.Connections
	ModelConfigurations modelconfigapi.Configurations
	Onboarding          onboardingapi.Onboarding
	GateShare           *shareapi.Links
	GateShareNonces     shareapi.Nonces
	GateShareTickets    shareapi.Tickets
	GateShareSessions   *gateshare.PreviewSessionHub
	GateShareLimiter    *gateshare.IPLimiter
	// Embed backs the preview-page chat drawer (tickets + bearer sessions).
	Embed shareapi.Embedding
	// PageBridge relays page_* tool commands to drawers that allow them.
	PageBridge *pagebridge.Hub
	// PublicAdvertise is the browser-facing base for preview links.
	// Gate/review share URLs mint from Request.Host instead. Public CSRF
	// compares Origin/Referer to this request's Host (never client
	// X-Forwarded-Host; advertise host is not used for CSRF).
	PublicAdvertise string
	// PreviewExpose maps gateway connections to browser preview exposure strategies.
	PreviewExpose previewapi.Selector
	// FrameAncestors are the origins allowed to embed workspace pages.
	FrameAncestors []string
	Team           onboardingapi.Team
	SSHKeys        identityapi.SSHKeys
	// SSHGateway is nil when the SSH gateway is disabled.
	SSHGateway *SSHGatewayInfo
	// CanViewAudit optionally overrides the default audit ACL
	// (is_admin OR authenticated user who can UpdateWorkspace). Tests use this
	// to simulate a read-only member denial while production keeps the hook nil.
	CanViewAudit func(username string) bool
	// InjectBundles serves ConfigHome .tgz for gateway SANDBOX_INJECT (no session auth).
	InjectBundles *sandbox.BundleStore
	// Blobs serves externalized attachment bytes (GET /api/blobs/:id).
	Blobs blob.Store
	// OpenCodeCatalog backs the OpenCode provider / model pickers. Nil disables
	// the endpoints, leaving the UI on hand-typed ids.
	OpenCodeCatalog    *opencodecatalog.Store
	doctorMu           sync.Mutex
	doctorSessions     map[string]doctorArtifactSession
	doctorScopeOnce    sync.Once
	previewMainMu      sync.Mutex
	previewMainStreams map[previewMainStreamKey]*previewMainStream
}
