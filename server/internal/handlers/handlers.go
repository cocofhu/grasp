// Package handlers implements the REST + WS API binding services and the
// FSM engine to HTTP. Response shapes mirror the frontend types so the Vue
// app maps responses to its view models with minimal transformation.
package handlers

import (
	"context"
	"sync"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/artifact/api"
	auditapi "github.com/cocofhu/grasp/internal/audit/api"
	"github.com/cocofhu/grasp/internal/blob"
	deviceapi "github.com/cocofhu/grasp/internal/credential/api/device"
	"github.com/cocofhu/grasp/internal/handlers/internal/ports"
	"github.com/cocofhu/grasp/internal/handlers/internal/workflowchat"
	identityapi "github.com/cocofhu/grasp/internal/identity/api"
	modelconfigapi "github.com/cocofhu/grasp/internal/modelconfig/api"
	"github.com/cocofhu/grasp/internal/models"
	notificationapi "github.com/cocofhu/grasp/internal/notification/api"
	onboardingapi "github.com/cocofhu/grasp/internal/onboarding/api"
	"github.com/cocofhu/grasp/internal/plugin"
	registryapi "github.com/cocofhu/grasp/internal/preview/api"
	previewapi "github.com/cocofhu/grasp/internal/previewexpose/api"
	reportinghttp "github.com/cocofhu/grasp/internal/reporting/httpapi"
	shareapi "github.com/cocofhu/grasp/internal/share/api"
	"github.com/cocofhu/grasp/internal/shutdown"
	workflowapi "github.com/cocofhu/grasp/internal/workflow/api"
	workspaceapi "github.com/cocofhu/grasp/internal/workspace/api"
	changesapi "github.com/cocofhu/grasp/internal/workspacechanges/api"
)

// Handlers bundles dependencies for route handlers.
type Handlers struct {
	Maintenance         func(context.Context, bool) (map[string]any, error)
	WF                  workflowapi.Catalog
	WorkflowEdit        workflowapi.Editor
	WorkflowHistory     workflowapi.History
	Workspace           ports.Workspace
	Reporting           reportinghttp.TokenStats
	Runs                ports.Runs
	Arts                api.Service
	APIKeys             identityapi.WorkflowAPIKeys
	Agents              agentapi.Profiles
	AgentWorkspace      agentapi.Workspace
	SharedAgent         agentapi.SharedSettings
	Dash                reportinghttp.Dashboard
	Sbx                 ports.Sandbox
	Changes             changesapi.Reader
	Plugins             *plugin.Host // the router serves the routes the selected plugins register
	Eng                 ports.Engine
	MCP                 ports.MCP
	Solo                ports.Solo
	WorkflowSessionLink func(string) (models.Run, string, error)
	WorkflowTranscript  workflowchat.TranscriptReader
	Preview             registryapi.Access
	PreviewLanguage     registryapi.SandboxLanguage
	Issues              registryapi.Feedback
	Notifications       notificationapi.Service
	Settings            workspaceapi.Settings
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
